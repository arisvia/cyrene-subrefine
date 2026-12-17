package api

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/arisvia/cyrene-subrefine/internal/core/emitter"
)

// resolveFull reads the full-config switches from the URL. The console's link
// dialog bakes them into every link, so nothing is bound to the subscription:
//
//	&full=1                 request a complete config instead of the fragment
//	&inbounds=mixed,tun     which inbounds to keep (absent => every one the
//	                        template declares)
//	&ipv6=1|0               force the IPv6 posture (absent => template default)
//	&platform=openwrt       client platform, for template keys guarded by
//	                        "$platform" (absent => keep every guarded key)
//
// want is false for the plain fragment form.
func resolveFull(r *http.Request) (want bool, inbounds []string, ipv6 *bool, platform string) {
	q := r.URL.Query()
	switch strings.ToLower(q.Get("full")) {
	case "1", "true", "yes":
		want = true
	}
	if !want {
		return
	}
	if q.Has("inbounds") {
		ib := q.Get("inbounds")
		inbounds = []string{}
		if ib != "" && !strings.EqualFold(strings.TrimSpace(ib), "none") {
			for _, s := range strings.Split(ib, ",") {
				if s = strings.ToLower(strings.TrimSpace(s)); s != "" {
					inbounds = append(inbounds, s)
				}
			}
		}
	}
	if v := q.Get("ipv6"); v != "" {
		b := v == "1" || strings.EqualFold(v, "true")
		ipv6 = &b
	}
	platform = strings.ToLower(strings.TrimSpace(q.Get("platform")))
	return
}

// fullOptionsFor fills the "keep everything the template declares" default
// when the URL omitted &inbounds, so a bare &full=1 still yields a loadable
// config instead of one with every managed inbound stripped.
func fullOptionsFor(tmplInbounds []string, sel []string, ipv6 *bool, platform string) emitter.FullOptions {
	if sel == nil {
		sel = tmplInbounds
	}
	return emitter.FullOptions{Inbounds: sel, IPv6: ipv6, Platform: platform}
}

// handleAdminTemplates reports, per family, whether a full-config template is
// loaded and which inbound kinds it declares, so the console can render the
// right switches and reload status.
func (s *Server) handleAdminTemplates(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if tm, ok := s.templates.(TemplateManager); ok {
		json.NewEncoder(w).Encode(tm.Inspect())
		return
	}
	sb := emitter.FamilyOptions{Inbounds: []string{}}
	cl := emitter.FamilyOptions{Inbounds: []string{}}
	if s.templates != nil {
		a, b := s.templates.Options()
		if a.Inbounds == nil {
			a.Inbounds = []string{}
		}
		if b.Inbounds == nil {
			b.Inbounds = []string{}
		}
		sb, cl = a, b
	}
	json.NewEncoder(w).Encode(map[string]any{
		"dir_configured": false,
		"singbox":        sb,
		"clash":          cl,
	})
}

func (s *Server) handleAdminReloadTemplates(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	tm, ok := s.templates.(TemplateManager)
	if !ok {
		writeJSONError(w, http.StatusBadRequest, "template hot-reload is unavailable")
		return
	}
	if err := tm.Reload(); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	json.NewEncoder(w).Encode(tm.Inspect())
}
