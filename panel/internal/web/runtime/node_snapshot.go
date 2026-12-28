package runtime

import (
	"container/list"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"sync"
	"sync/atomic"

	"github.com/mhsanaei/3x-ui/v3/internal/util/wirecodec"
)

// RevisionedSnapshot contains exactly the same accounting/online data as the
// legacy RPCs. The digest covers complete canonical JSON, not a wall-clock
// counter, so restored nodes cannot falsely report an unchanged snapshot.
type RevisionedSnapshot struct {
	Revision  string          `json:"revision"`
	Unchanged bool            `json:"unchanged"`
	Data      json.RawMessage `json:"data,omitempty"`
	// Delta omits unchanged sections; a client verifies the reconstructed full
	// digest before any accounting or online state can reach the merger.
	Delta map[string]json.RawMessage `json:"delta,omitempty"`
}

const snapshotCacheLimit = 2 << 20
const snapshotTotalCacheLimit = 32 << 20
const snapshotCacheMaxEntries = 128

var snapshotSectionNames = []string{"Inbounds", "OnlineEmails", "ManagedAliases", "OnlineTree", "ActiveInboundTree", "LastOnlineMap", "HostGroups"}

type snapshotEntry struct {
	key      uint64
	revision string
	data     []byte
}

var snapshotLRU = struct {
	sync.Mutex
	bytes   int
	order   *list.List
	entries map[uint64]*list.Element
}{order: list.New(), entries: make(map[uint64]*list.Element)}

var snapshotKeySequence atomic.Uint64

func snapshotCached(key uint64) snapshotEntry {
	snapshotLRU.Lock()
	defer snapshotLRU.Unlock()
	if e := snapshotLRU.entries[key]; e != nil {
		snapshotLRU.order.MoveToFront(e)
		return e.Value.(snapshotEntry)
	}
	return snapshotEntry{}
}
func snapshotDropLocked(key uint64) {
	if e := snapshotLRU.entries[key]; e != nil {
		snapshotLRU.bytes -= len(e.Value.(snapshotEntry).data)
		snapshotLRU.order.Remove(e)
		delete(snapshotLRU.entries, key)
	}
}
func snapshotStore(key uint64, rev string, data []byte) {
	snapshotLRU.Lock()
	defer snapshotLRU.Unlock()
	snapshotDropLocked(key)
	if len(data) == 0 || len(data) > snapshotCacheLimit {
		return
	}
	for snapshotLRU.bytes+len(data) > snapshotTotalCacheLimit || len(snapshotLRU.entries) >= snapshotCacheMaxEntries {
		last := snapshotLRU.order.Back()
		snapshotDropLocked(last.Value.(snapshotEntry).key)
	}
	snapshotLRU.entries[key] = snapshotLRU.order.PushFront(snapshotEntry{key, rev, append([]byte(nil), data...)})
	snapshotLRU.bytes += len(data)
}

// SnapshotBatch emits only sections whose content hashes differ from the
// caller's cached revision. Full and delta representations are serialized
// canonically so the receiver can verify the exact reconstructed snapshot.
func SnapshotBatch(snap *TrafficSnapshot, current string, revisions url.Values) (RevisionedSnapshot, error) {
	raw, err := json.Marshal(snap)
	if err != nil {
		return RevisionedSnapshot{}, err
	}
	var sections map[string]json.RawMessage
	if err = json.Unmarshal(raw, &sections); err != nil {
		return RevisionedSnapshot{}, err
	}
	raw, err = json.Marshal(sections)
	if err != nil {
		return RevisionedSnapshot{}, err
	}
	if len(raw) > 32<<20 {
		return RevisionedSnapshot{}, errors.New("snapshot too large for batch")
	}
	rev := wirecodec.Sha256Hex(raw)
	if current == rev {
		return RevisionedSnapshot{Revision: rev, Unchanged: true}, nil
	}
	delta := map[string]json.RawMessage{}
	canDelta := current != ""
	for _, name := range snapshotSectionNames {
		value, ok := sections[name]
		if !ok {
			canDelta = false
			break
		}
		previous := revisions.Get(name)
		if previous == "" {
			canDelta = false
			break
		}
		if previous != wirecodec.Sha256Hex(value) {
			delta[name] = value
		}
	}
	if canDelta && len(delta) > 0 && len(delta) < len(sections) {
		return RevisionedSnapshot{Revision: rev, Delta: delta}, nil
	}
	return RevisionedSnapshot{Revision: rev, Data: raw}, nil
}

func (r *Remote) fetchRevisionedSnapshot(ctx context.Context) (result *TrafficSnapshot, resultErr error) {
	r.snapshotMu.Lock()
	defer r.snapshotMu.Unlock()
	if r.snapshotKey == 0 {
		r.snapshotKey = snapshotKeySequence.Add(1)
	}
	key := r.snapshotKey
	defer func() {
		if resultErr != nil {
			snapshotStore(key, "", nil)
		}
	}()
	cached := snapshotCached(key)
	params := url.Values{"revision": []string{cached.revision}}
	var previous map[string]json.RawMessage
	if len(cached.data) > 0 && json.Unmarshal(cached.data, &previous) == nil {
		for _, k := range snapshotSectionNames {
			if value, ok := previous[k]; ok {
				params.Set(k, wirecodec.Sha256Hex(value))
			}
		}
	}
	env, err := r.do(ctx, http.MethodGet, "panel/api/nodes/snapshot?"+params.Encode(), nil)
	if err != nil {
		snapshotStore(key, "", nil)
		return nil, err
	}
	var batch RevisionedSnapshot
	if err = json.Unmarshal(env.Obj, &batch); err != nil {
		return nil, err
	}
	if batch.Unchanged {
		if len(cached.data) == 0 || batch.Revision != cached.revision || len(batch.Data) != 0 || len(batch.Delta) != 0 {
			return nil, errors.New("invalid unchanged snapshot")
		}
		batch.Data = cached.data
	} else if len(batch.Delta) > 0 {
		if len(previous) == 0 || len(batch.Data) > 0 {
			return nil, errors.New("invalid snapshot delta")
		}
		for name, value := range batch.Delta {
			if _, ok := previous[name]; !ok {
				return nil, errors.New("unknown delta section")
			}
			previous[name] = value
		}
		batch.Data, err = json.Marshal(previous)
		if err != nil {
			return nil, err
		}
	}
	if len(batch.Data) == 0 || wirecodec.Sha256Hex(batch.Data) != batch.Revision {
		return nil, errors.New("snapshot revision mismatch")
	}
	var snap TrafficSnapshot
	if err = json.Unmarshal(batch.Data, &snap); err != nil {
		return nil, err
	}
	if snap.Inbounds == nil || snap.LastOnlineMap == nil {
		return nil, errors.New("incomplete revisioned snapshot")
	}
	// Decode fresh each time: FilterNodeSnapshot modifies the returned object.
	if !batch.Unchanged {
		snapshotStore(key, batch.Revision, batch.Data)
	}
	return &snap, nil
}
