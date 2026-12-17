package model

import (
	"net/url"
	"strings"
)

// SubscriptionInfo carries the account metadata an airport reports next to
// its node list (the sublink `subscription-userinfo` / `profile-update-interval`
// response headers). It is captured from every upstream at fetch time and
// re-emitted on deliveries so clients can show expiry and traffic.
type SubscriptionInfo struct {
	// Upload/Download/Total are bytes, as the header defines them.
	Upload   int64 `json:"upload,omitempty"`
	Download int64 `json:"download,omitempty"`
	Total    int64 `json:"total,omitempty"`
	// Expire is unix seconds; 0 means the upstream does not report one.
	Expire int64 `json:"expire,omitempty"`
	// UpdateInterval is profile-update-interval in whole hours; 0 = absent.
	UpdateInterval int `json:"update_interval,omitempty"`
	// Reported distinguishes "upstream sent the header with zero values"
	// from "upstream sent nothing at all".
	Reported bool `json:"reported,omitempty"`
}

// SourceInfo is one upstream's own numbers plus the URL they came from, so
// the console can show per-account expiry/traffic and fetch diagnostics for
// merged subscriptions.
type SourceInfo struct {
	Source   string `json:"source"`
	Nodes    int    `json:"nodes,omitempty"`
	Disabled bool   `json:"disabled,omitempty"`
	Error    string `json:"error,omitempty"`
	SubscriptionInfo
}

// MergeSubscriptionInfos folds per-source account data into the single view
// delivered to clients: usage sums across the accounts, expiry takes the
// earliest reported one, refresh interval the shortest. Sources that reported
// nothing are skipped; nil when nobody reported at all.
func MergeSubscriptionInfos(list []*SubscriptionInfo) *SubscriptionInfo {
	out := &SubscriptionInfo{}
	for _, in := range list {
		if in == nil || !in.Reported {
			continue
		}
		out.Reported = true
		out.Upload += in.Upload
		out.Download += in.Download
		out.Total += in.Total
		if in.Expire > 0 && (out.Expire == 0 || in.Expire < out.Expire) {
			out.Expire = in.Expire
		}
		if in.UpdateInterval > 0 && (out.UpdateInterval == 0 || in.UpdateInterval < out.UpdateInterval) {
			out.UpdateInterval = in.UpdateInterval
		}
	}
	if !out.Reported {
		return nil
	}
	return out
}

const backupRedactedQuery = "__cyrene_redacted__=1"

// RedactSource strips inline credentials, query tokens, fragments, and HTTP
// basic auth from a source string. When backupStyle is true it emits stable
// sentinel placeholders that backup restore checks via HasRedactedSource.
func RedactSource(src string, backupStyle bool) string {
	trimmed := strings.TrimSpace(src)
	if !strings.HasPrefix(trimmed, "http://") && !strings.HasPrefix(trimmed, "https://") {
		if scheme, _, ok := strings.Cut(trimmed, "://"); ok && len(scheme) > 0 && len(scheme) <= 16 && !strings.ContainsAny(scheme, " \t\r\n") {
			if backupStyle {
				return scheme + "://<redacted>"
			}
			return scheme + "://…"
		}
		if backupStyle {
			return "<inline-redacted>"
		}
		return "<inline>"
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "<invalid-url>"
	}
	if u.User != nil {
		if backupStyle {
			u.User = url.User("redacted")
		} else {
			u.User = url.User("x")
		}
	}
	if u.RawQuery != "" {
		if backupStyle {
			u.RawQuery = backupRedactedQuery
		} else {
			u.RawQuery = "…"
		}
	}
	u.Fragment = ""
	return u.String()
}

// HasRedactedSource reports whether any source entry carries a redacted backup marker.
func HasRedactedSource(list []string) bool {
	for _, s := range list {
		if strings.Contains(s, "://<redacted>") || strings.Contains(s, "://redacted@") || s == "<inline-redacted>" || strings.Contains(s, backupRedactedQuery) {
			return true
		}
	}
	return false
}
