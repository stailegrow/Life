package trafficlog

import (
	"fmt"
	"testing"
	"time"
)

func TestSourcesGroupsClientAddresses(t *testing.T) {
	s, path := openTestStore(t)
	now := time.Now()
	line := func(ip, email string) string {
		return fmt.Sprintf("%s from %s:4444 accepted tcp:vk.com:443 [in-443 >> direct] email: %s\n",
			now.In(testLoc).Format("2006/01/02 15:04:05.000000"), ip, email)
	}
	appendLog(t, path, line("95.24.10.1", "anna")+line("95.24.10.1", "anna")+line("95.24.10.1", "bob")+line("178.66.1.2", "anna"))
	mustCollect(t, s, path, 4)
	rows, err := s.Sources(t.Context(), TrafficFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprintf("%+v", rows); got != fmt.Sprintf("[{IP:95.24.10.1 Connections:3 Clients:[anna bob] LastSeen:%d} {IP:178.66.1.2 Connections:1 Clients:[anna] LastSeen:%d}]", now.Unix(), now.Unix()) {
		t.Fatalf("sources = %s", got)
	}
	rows, err = s.Sources(t.Context(), TrafficFilter{Email: "bob"})
	if err != nil || len(rows) != 1 || rows[0].Connections != 1 {
		t.Fatalf("sources for bob = %+v, %v", rows, err)
	}
}
