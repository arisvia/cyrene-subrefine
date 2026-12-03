package fetcher

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/arisvia/cyrene-subrefine/internal/core/model"
	"github.com/arisvia/cyrene-subrefine/internal/core/parser"
)

// maxBodyBytes bounds one upstream response to avoid OOM.
const maxBodyBytes = 10 << 20

type Fetcher struct {
	client *http.Client
}

func New(timeout time.Duration) *Fetcher {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	return &Fetcher{
		client: &http.Client{
			Timeout: timeout,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 10 {
					return errors.New("stopped after 10 redirects")
				}
				return validateRedirectTarget(req, via[0])
			},
		},
	}
}

func unwrapURLError(err error) error {
	// *url.Error embeds the full request URL, whose query may carry an
	// airport's account token; keep only the underlying cause.
	if ue, ok := errors.AsType[*url.Error](err); ok {
		return ue.Err
	}
	return err
}

func isLinkLocalIP(ip net.IP) bool {
	return ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast()
}

func isRestrictedIP(ip net.IP) bool {
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() || ip.IsMulticast() || isLinkLocalIP(ip)
}

func resolvesLocalOrPrivate(ctx context.Context, host string) (local bool, linkLocal bool, err error) {
	if host == "" {
		return false, false, errors.New("empty host")
	}
	if ip := net.ParseIP(host); ip != nil {
		return isRestrictedIP(ip), isLinkLocalIP(ip), nil
	}
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return false, false, err
	}
	for _, addr := range addrs {
		if isLinkLocalIP(addr.IP) {
			return true, true, nil
		}
		if isRestrictedIP(addr.IP) {
			local = true
		}
	}
	return local, false, nil
}

func validateRedirectTarget(req, initial *http.Request) error {
	scheme := strings.ToLower(req.URL.Scheme)
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("redirect to unsupported scheme %q", req.URL.Scheme)
	}
	local, linkLocal, err := resolvesLocalOrPrivate(req.Context(), req.URL.Hostname())
	if err != nil {
		return fmt.Errorf("redirect target lookup failed: %w", err)
	}
	if linkLocal {
		return errors.New("redirect to link-local address blocked")
	}
	initLocal, _, initErr := resolvesLocalOrPrivate(initial.Context(), initial.URL.Hostname())
	if (initErr != nil || !initLocal) && local {
		return errors.New("redirect from public source to private/loopback address blocked")
	}
	return nil
}

// FetchSubscription downloads and parses a subscription URL into ProxyNodes,
// returning the airport-reported account metadata (expiry/traffic headers)
// alongside - nil when the upstream sends none.
func (f *Fetcher) FetchSubscription(ctx context.Context, subURL string, customUA string) ([]*model.ProxyNode, *model.SubscriptionInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, subURL, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("create request failed: %w", unwrapURLError(err))
	}
	if ip := net.ParseIP(req.URL.Hostname()); ip != nil && isLinkLocalIP(ip) {
		return nil, nil, errors.New("link-local address is not allowed")
	}

	if customUA != "" {
		req.Header.Set("User-Agent", customUA)
	} else {
		req.Header.Set("User-Agent", "v2rayN/6.23 cyrene-subrefine/1.0")
	}

	resp, err := f.client.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("fetch url failed: %w", unwrapURLError(err))
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, nil, fmt.Errorf("unexpected http status: %d", resp.StatusCode)
	}

	// Read one byte past the cap so an oversized body is rejected instead of
	// being silently truncated into a plausible-looking partial node list.
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	if err != nil {
		return nil, nil, fmt.Errorf("read body failed: %w", err)
	}
	if len(data) > maxBodyBytes {
		return nil, nil, fmt.Errorf("response body exceeds %d MB", maxBodyBytes>>20)
	}

	nodes, err := parser.ParseSubscription(data)
	if err != nil {
		return nil, nil, err
	}
	return nodes, ParseSubscriptionInfo(resp.Header), nil
}

// ParseSubscriptionInfo extracts the sublink account headers. Values are
// `key=value` pairs separated by semicolons, with or without spacing;
// unparsable numbers are treated as absent rather than failing the fetch -
// the node list is the payload, this is decoration.
func ParseSubscriptionInfo(h http.Header) *model.SubscriptionInfo {
	info := &model.SubscriptionInfo{}
	if raw := h.Get("subscription-userinfo"); raw != "" {
		for _, pair := range strings.Split(raw, ";") {
			k, v, ok := strings.Cut(strings.TrimSpace(pair), "=")
			if !ok {
				continue
			}
			n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
			if err != nil {
				continue
			}
			switch strings.ToLower(strings.TrimSpace(k)) {
			case "upload":
				info.Upload = n
			case "download":
				info.Download = n
			case "total":
				info.Total = n
			case "expire":
				info.Expire = n
			}
		}
		info.Reported = true
	}
	if raw := h.Get("profile-update-interval"); raw != "" {
		if n, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil && n > 0 {
			info.UpdateInterval = n
			info.Reported = true
		}
	}
	if !info.Reported {
		return nil
	}
	return info
}
