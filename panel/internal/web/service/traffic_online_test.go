package service

import (
	"fmt"
	"sort"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/trafficlog"
)

func TestOnlineSnapshotKeysServersLikeTrafficPull(t *testing.T) {
	nodes := []*model.Node{
		{Id: 4, Name: "Germany", Guid: "g-de"},
		{Id: 6, Name: "Clone A", Guid: "g-clone"},
		{Id: 7, Name: "Clone B", Guid: "g-clone"},
	}
	keys := TrafficServerKeys(nodes, "g-self")
	online := map[string][]string{
		"g-self":  {"anna"},
		"g-de":    {"bob"},
		"node:6":  {"cid"},
		"g-child": {"dan"},
	}
	snap := onlineSnapshot(online, "g-self", nodes, keys)

	var got []string
	for key, sv := range snap {
		got = append(got, fmt.Sprintf("%s=%s:%v", key, sv.Name, sv.Emails))
	}
	sort.Strings(got)
	want := "[local=:[anna] node:g-child=g-child:[dan] node:g-de=Germany:[bob] node:node:6=Clone A:[cid]]"
	if fmt.Sprint(got) != want {
		t.Fatalf("snapshot\n got %v\nwant %s", got, want)
	}
	if keys[4] != "node:g-de" || keys[6] != "node:node:6" {
		t.Fatalf("pull keys = %v; must match the snapshot keys", keys)
	}
	if _, ok := snap[trafficlog.LocalServer]; !ok {
		t.Fatal("this panel's own clients are missing")
	}
}
