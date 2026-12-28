package service

import (
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

// Switching a Vision inbound from TCP to XHTTP left Vision in its settings; a
// node pushed it to the running core, which then rejected every TCP request.
func TestUpdateInbound_TransportWithoutVisionStripsClientFlow(t *testing.T) {
	db := initFlowTestDB(t)
	ibSvc := &InboundService{}
	cs := &ClientService{}
	const email = "shared@x"
	const uid = "ce8d33df-3a64-4f10-8f9b-91c3a8e0d002"
	clients := `{"clients":[{"id":"` + uid + `","email":"` + email + `","flow":"` + visionTest + `","subId":"s1","enable":true}]}`

	sibling := &model.Inbound{
		Tag: "sib-tcp", Enable: true, Port: 52201, Protocol: model.VLESS,
		StreamSettings: `{"network":"tcp","security":"reality"}`, Settings: clients,
	}
	target := &model.Inbound{
		Tag: "tgt-tcp", Enable: true, Port: 52202, Protocol: model.VLESS,
		StreamSettings: `{"network":"tcp","security":"reality"}`, Settings: clients,
	}
	for _, ib := range []*model.Inbound{sibling, target} {
		if err := db.Create(ib).Error; err != nil {
			t.Fatalf("create %s: %v", ib.Tag, err)
		}
		got, _ := ibSvc.GetClients(ib)
		if err := cs.SyncInbound(nil, ib.Id, got); err != nil {
			t.Fatalf("sync %s: %v", ib.Tag, err)
		}
	}

	upd := *target
	upd.Port = 52203
	upd.StreamSettings = `{"network":"xhttp","security":"reality","xhttpSettings":{"path":"/x","mode":"packet-up"}}`
	if _, _, err := ibSvc.UpdateInbound(&upd); err != nil {
		t.Fatalf("UpdateInbound: %v", err)
	}

	reloaded, err := ibSvc.GetInbound(target.Id)
	if err != nil {
		t.Fatalf("GetInbound: %v", err)
	}
	if f := clientFlowsInSettings(t, reloaded.Settings)[email]; f != "" {
		t.Errorf("XHTTP settings flow = %q, want empty", f)
	}
	list, err := cs.ListForInbound(nil, target.Id)
	if err != nil {
		t.Fatalf("ListForInbound(target): %v", err)
	}
	if len(list) != 1 || list[0].Flow != "" {
		t.Errorf("XHTTP flow_override = %#v, want empty", list)
	}
	sList, err := cs.ListForInbound(nil, sibling.Id)
	if err != nil {
		t.Fatalf("ListForInbound(sibling): %v", err)
	}
	if len(sList) != 1 || sList[0].Flow != visionTest {
		t.Errorf("TCP sibling flow_override = %#v, want Vision kept", sList)
	}
}

func TestAddInbound_TransportWithoutVisionStripsClientFlow(t *testing.T) {
	initFlowTestDB(t)
	ibSvc := &InboundService{}
	in := &model.Inbound{
		Tag: "add-xhttp", Enable: true, Port: 52204, Protocol: model.VLESS,
		StreamSettings: `{"network":"xhttp","security":"reality","xhttpSettings":{"path":"/x","mode":"packet-up"}}`,
		Settings:       `{"clients":[{"id":"u2","email":"b@x","flow":"` + visionTest + `","subId":"s2","enable":true}]}`,
	}
	if _, _, err := ibSvc.AddInbound(in); err != nil {
		t.Fatalf("AddInbound: %v", err)
	}
	got, err := ibSvc.GetInbound(in.Id)
	if err != nil {
		t.Fatalf("GetInbound: %v", err)
	}
	if f := clientFlowsInSettings(t, got.Settings)["b@x"]; f != "" {
		t.Errorf("settings flow = %q, want empty on an XHTTP inbound", f)
	}
	list, err := ibSvc.clientService.ListForInbound(nil, in.Id)
	if err != nil {
		t.Fatalf("ListForInbound: %v", err)
	}
	if len(list) != 1 || list[0].Flow != "" {
		t.Errorf("flow_override = %#v, want empty", list)
	}
}

// Rows stored before the fix keep Vision on XHTTP inbounds until something
// re-saves them; the boot migration has to clear them on its own.
func TestMigrationStripsVisionFromInboundsThatCannotCarryIt(t *testing.T) {
	db := initFlowTestDB(t)
	ibSvc := &InboundService{}
	cs := &ClientService{}
	clients := `{"clients":[{"id":"ce8d33df-3a64-4f10-8f9b-91c3a8e0d003","email":"old@x","flow":"` + visionTest + `","subId":"s3","enable":true}]}`
	stale := &model.Inbound{
		Tag: "stale-xhttp", Enable: true, Port: 52301, Protocol: model.VLESS,
		StreamSettings: `{"network":"xhttp","security":"reality"}`, Settings: clients,
	}
	tcp := &model.Inbound{
		Tag: "keep-tcp", Enable: true, Port: 52302, Protocol: model.VLESS,
		StreamSettings: `{"network":"tcp","security":"reality"}`, Settings: clients,
	}
	for _, ib := range []*model.Inbound{stale, tcp} {
		if err := db.Create(ib).Error; err != nil {
			t.Fatalf("create %s: %v", ib.Tag, err)
		}
		got, _ := ibSvc.GetClients(ib)
		if err := cs.SyncInbound(nil, ib.Id, got); err != nil {
			t.Fatalf("sync %s: %v", ib.Tag, err)
		}
	}

	ibSvc.MigrationStripUncarriedFlow()

	flows := map[string]string{}
	for _, ib := range []*model.Inbound{stale, tcp} {
		reloaded, err := ibSvc.GetInbound(ib.Id)
		if err != nil {
			t.Fatalf("GetInbound %s: %v", ib.Tag, err)
		}
		list, err := cs.ListForInbound(nil, ib.Id)
		if err != nil || len(list) != 1 {
			t.Fatalf("ListForInbound %s: %#v, %v", ib.Tag, list, err)
		}
		flows[ib.Tag] = clientFlowsInSettings(t, reloaded.Settings)["old@x"] + "|" + list[0].Flow
	}
	if flows["stale-xhttp"] != "|" || flows["keep-tcp"] != visionTest+"|"+visionTest {
		t.Fatalf("settings|override flows = %v, want XHTTP cleared and TCP kept", flows)
	}
}

// On the live master the XHTTP inbound's settings had no flow left while its
// flow_override rows still said Vision, so a settings-only repair missed them.
func TestMigrationClearsVisionOverrideWhenSettingsAlreadyHaveNone(t *testing.T) {
	db := initFlowTestDB(t)
	ibSvc := &InboundService{}
	cs := &ClientService{}
	ib := &model.Inbound{
		Tag: "override-only", Enable: true, Port: 52401, Protocol: model.VLESS,
		StreamSettings: `{"network":"tcp","security":"reality"}`,
		Settings:       `{"clients":[{"id":"ce8d33df-3a64-4f10-8f9b-91c3a8e0d004","email":"ov@x","flow":"` + visionTest + `","subId":"s4","enable":true}]}`,
	}
	if err := db.Create(ib).Error; err != nil {
		t.Fatalf("create: %v", err)
	}
	got, _ := ibSvc.GetClients(ib)
	if err := cs.SyncInbound(nil, ib.Id, got); err != nil {
		t.Fatalf("sync: %v", err)
	}
	if err := db.Model(&model.Inbound{}).Where("id = ?", ib.Id).Updates(map[string]any{
		"stream_settings": `{"network":"xhttp","security":"reality"}`,
		"settings":        `{"clients":[{"id":"ce8d33df-3a64-4f10-8f9b-91c3a8e0d004","email":"ov@x","flow":"","subId":"s4","enable":true}]}`,
	}).Error; err != nil {
		t.Fatalf("age the row: %v", err)
	}

	ibSvc.MigrationStripUncarriedFlow()

	list, err := cs.ListForInbound(nil, ib.Id)
	if err != nil || len(list) != 1 {
		t.Fatalf("ListForInbound: %#v, %v", list, err)
	}
	if list[0].Flow != "" {
		t.Fatalf("flow_override = %q, want empty on an XHTTP inbound", list[0].Flow)
	}
}
