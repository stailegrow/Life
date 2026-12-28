package sub

import (
	"strings"

	"github.com/mhsanaei/3x-ui/v3/internal/database"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

type LinkProvider struct {
	settingService service.SettingService
}

func NewLinkProvider() *LinkProvider {
	return &LinkProvider{}
}

func (p *LinkProvider) build(host string) *SubService {
	remarkTemplate, _ := p.settingService.GetRemarkTemplate()
	svc := NewSubService(remarkTemplate)
	svc.PrepareForRequest(host)
	return svc
}

func (p *LinkProvider) SubLinksForSubId(host, subId string) ([]string, error) {
	svc := p.build(host)
	links, _, _, _, err := svc.GetSubs(subId, host)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(links))
	for _, l := range links {
		out = append(out, splitLinkLines(l)...)
	}
	return out, nil
}

func (p *LinkProvider) LinksForClient(host string, inbound *model.Inbound, email string) []string {
	svc := p.build(host)
	svc.projectThroughFallbackMaster(inbound)
	// The per-client QR/export path only needs one normalized record. Keep the
	// existing full-list/settings fallback on a miss (including unsynced or
	// settings-only inbounds). Tunnel fields must still use per-inbound JSON.
	if database.GetDB() != nil && inbound.Id > 0 && inbound.Protocol != model.WireGuard && inbound.Protocol != model.AmneziaWG {
		if client, err := (&service.ClientService{}).FindForInboundByEmail(nil, inbound.Id, email); err == nil && client != nil {
			svc.primeLinkClients(inbound.Id, []model.Client{*client}, false)
		}
	}
	baseEps := svc.hostEndpoints(inbound, "raw")
	if client, ok := svc.clientForLink(inbound, email); ok {
		effectiveEps, bound := svc.clientHostEndpoints(inbound, client, "raw", baseEps)
		if bound && len(effectiveEps) == 0 {
			return nil
		}
		if len(effectiveEps) > 0 {
			if link := svc.linkFromHosts(inbound, client, effectiveEps); link != "" {
				return splitLinkLines(link)
			}
		}
	}
	return splitLinkLines(svc.GetLink(inbound, email))
}

func (p *LinkProvider) LinksForInbounds(host string, inbounds []*model.Inbound) []string {
	svc := p.build(host)
	var out []string
	for _, inbound := range inbounds {
		out = append(out, svc.inboundLinks(inbound)...)
	}
	return out
}

func splitLinkLines(raw string) []string {
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, "\n")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
