package api

import (
	"encoding/base64"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/arisvia/cyrene-subrefine/internal/core/emitter"
	"github.com/arisvia/cyrene-subrefine/internal/core/model"
	"github.com/arisvia/cyrene-subrefine/internal/service"
)

// DetectTarget negotiates the target format based on query parameter 'target' or client User-Agent.
func DetectTarget(r *http.Request) string {
	qTarget := strings.ToLower(r.URL.Query().Get("target"))
	switch qTarget {
	case "sing-box", "singbox", "sb":
		return TargetSingbox
	case "clash", "clash.meta", "mihomo":
		return TargetClash
	case "uri", "base64", "v2ray":
		return TargetURI
	}

	ua := strings.ToLower(r.Header.Get("User-Agent"))
	if strings.Contains(ua, "sing-box") ||
		strings.Contains(ua, "nekobox") ||
		strings.Contains(ua, "nekoray") ||
		strings.Contains(ua, "hiddify") ||
		strings.Contains(ua, "karing") ||
		strings.HasPrefix(ua, "sfa/") ||
		strings.HasPrefix(ua, "sfi/") ||
		strings.HasPrefix(ua, "sfm/") ||
		strings.HasPrefix(ua, "sft/") {
		return TargetSingbox
	}
	if strings.Contains(ua, "clash") ||
		strings.Contains(ua, "mihomo") ||
		strings.Contains(ua, "stash") ||
		strings.Contains(ua, "flclash") ||
		strings.Contains(ua, "metacubex") {
		return TargetClash
	}

	// Default fallback to standard base64 URI list
	return TargetURI
}

func (s *Server) handleSubscribe(w http.ResponseWriter, r *http.Request) {
	// The delivery URL carries the token and the body carries node credentials.
	w.Header().Set("Cache-Control", "no-store")
	subID := r.PathValue("id")
	token := r.URL.Query().Get("token")
	if token == "" {
		// Allow token passed in Authorization: Bearer <token>
		if parts := strings.SplitN(r.Header.Get("Authorization"), " ", 2); len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") {
			token = strings.TrimSpace(parts[1])
		}
	}

	_, ref, nodes, err := s.subManager.Resolve(subID, token)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrUnauthorized), errors.Is(err, service.ErrDisabled):
			writeJSONError(w, http.StatusForbidden, "invalid subscription or token")
		case errors.Is(err, service.ErrUpstream):
			// Authenticated, but nothing could be fetched: say so instead of
			// 403, which clients read as a revoked link, or an empty 200,
			// which they would apply over a working config.
			log.Printf("[cyrene-subrefine] %s: %v", subID, err)
			writeJSONError(w, http.StatusBadGateway, "upstream sources unavailable")
		default:
			log.Printf("[cyrene-subrefine] %s: resolve failed: %v", subID, err)
			writeJSONError(w, http.StatusInternalServerError, "subscription unavailable")
		}
		return
	}

	// Per-key blacklist: the shared upstream cache keeps the full set; only
	// this delivery drops withheld nodes.
	nodes = model.FilterDisabled(nodes, ref.Disabled)

	// Re-emit the airport's account metadata so clients show expiry/traffic.
	// Usage is account-level, so the merged view is served to every key.
	if info, _, _ := s.subscriptionMeta(subID); info != nil {
		w.Header().Set("subscription-userinfo",
			"upload="+strconv.FormatInt(info.Upload, 10)+
				"; download="+strconv.FormatInt(info.Download, 10)+
				"; total="+strconv.FormatInt(info.Total, 10)+
				"; expire="+strconv.FormatInt(info.Expire, 10))
		if info.UpdateInterval > 0 {
			w.Header().Set("profile-update-interval", strconv.Itoa(info.UpdateInterval))
		}
	}

	target := DetectTarget(r)
	wantFull, inbounds, ipv6, platform := resolveFull(r)

	switch target {
	case TargetSingbox:
		if skipped := emitter.SingboxSkipped(nodes); len(skipped) > 0 {
			w.Header().Set("X-Cyrene-Subrefine-Skipped", "wireguard="+strconv.Itoa(len(skipped)))
			log.Printf("[cyrene-subrefine] %s: sing-box target dropped %d wireguard node(s) (no wireguard outbound since sing-box 1.13); clash and uri targets still carry them", subID, len(skipped))
		}
		var tmpl *emitter.SingboxTemplate
		if wantFull && s.templates != nil {
			tmpl = s.templates.SingboxTemplate()
		}
		if s.deliverTarget(w, subID, wantFull, tmpl != nil, "singbox", "sing-box", "application/json; charset=utf-8",
			func() ([]byte, error) {
				return tmpl.Render(nodes, fullOptionsFor(tmpl.InboundOptions(), inbounds, ipv6, platform))
			},
			func() ([]byte, error) { return emitter.ToSingboxJSON(nodes) },
			"singbox",
		) {
			return
		}

	case TargetClash:
		var tmpl *emitter.ClashFullTemplate
		if wantFull && s.templates != nil {
			tmpl = s.templates.ClashTemplate()
		}
		if s.deliverTarget(w, subID, wantFull, tmpl != nil, "clash", "clash", "text/yaml; charset=utf-8",
			func() ([]byte, error) {
				return tmpl.Render(nodes, fullOptionsFor(tmpl.InboundOptions(), inbounds, ipv6, platform))
			},
			func() ([]byte, error) { return emitter.ToClashYAML(nodes) },
			"clash",
		) {
			return
		}

	default: // TargetURI (Base64)
		var sb strings.Builder
		for _, n := range nodes {
			u, err := emitter.ToURI(n)
			if err == nil {
				sb.WriteString(u)
				sb.WriteString("\n")
			}
		}
		b64 := base64.StdEncoding.EncodeToString([]byte(sb.String()))
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write([]byte(b64))
	}
}

func (s *Server) deliverTarget(
	w http.ResponseWriter,
	subID string,
	wantFull bool,
	hasTemplate bool,
	fullHeader string,
	targetLabel string,
	contentType string,
	renderFull func() ([]byte, error),
	renderFragment func() ([]byte, error),
	fragmentErrTarget string,
) bool {
	if wantFull {
		if !hasTemplate {
			w.Header().Set("X-Cyrene-Subrefine-Full", "no-template")
			log.Printf("[cyrene-subrefine] %s: %s full requested but no template loaded, serving fragment", subID, targetLabel)
		} else {
			data, err := renderFull()
			switch {
			case err == nil:
				w.Header().Set("X-Cyrene-Subrefine-Full", fullHeader)
				w.Header().Set("Content-Type", contentType)
				w.Write(data)
				return true
			case errors.Is(err, emitter.ErrNoDeliverableNodes):
				w.Header().Set("X-Cyrene-Subrefine-Full", "empty-nodes")
				log.Printf("[cyrene-subrefine] %s: %s full has no deliverable nodes, serving fragment", subID, targetLabel)
			default:
				log.Printf("[cyrene-subrefine] %s: %s full render failed: %v", subID, targetLabel, err)
				writeJSONError(w, http.StatusInternalServerError, "render "+targetLabel+" full config failed")
				return true
			}
		}
	}

	data, err := renderFragment()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "generate "+fragmentErrTarget+" config failed")
		return true
	}
	w.Header().Set("Content-Type", contentType)
	w.Write(data)
	return true
}
