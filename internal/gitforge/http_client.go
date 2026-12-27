package gitforge

import (
	"crypto/tls"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/netguard"
)

const (
	forgeMaxRedirects = 10
	forgeDialTimeout  = 10 * time.Second
)

// forgeURLPolicy allows loopback (for local test servers and proxies on non-self ports)
// and private LAN addresses (for self-hosted GitLab/GHE instances), while blocking cloud
// metadata/IMDS, link-local, obfuscated numeric IPs, unspecified addresses, and Zenit Ops's
// own listen address/port.
var forgeURLPolicy = netguard.URLPolicy{
	AllowLoopback: true,
	BlockSelf:     true,
	BlockMetadata: true,
}

type transportPool struct {
	mu       sync.Mutex
	secure   *http.Transport
	insecure *http.Transport
}

var sharedTransports transportPool

func getSharedTransport(insecureSkipVerify bool) *http.Transport {
	sharedTransports.mu.Lock()
	defer sharedTransports.mu.Unlock()

	if insecureSkipVerify {
		if sharedTransports.insecure == nil {
			tr := cloneDefaultTransport()
			if tr.TLSClientConfig == nil {
				tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // explicitly requested for self-hosted instances
			} else {
				tr.TLSClientConfig = tr.TLSClientConfig.Clone()
				tr.TLSClientConfig.InsecureSkipVerify = true //nolint:gosec // explicitly requested for self-hosted instances
			}
			sharedTransports.insecure = tr
		}
		return sharedTransports.insecure
	}

	if sharedTransports.secure == nil {
		sharedTransports.secure = cloneDefaultTransport()
	}
	return sharedTransports.secure
}

func cloneDefaultTransport() *http.Transport {
	hardened := netguard.NewHardenedTransport(forgeDialTimeout, forgeURLPolicy)
	if base, ok := http.DefaultTransport.(*http.Transport); ok && base != nil {
		tr := base.Clone()
		tr.Proxy = nil
		tr.Dial = nil
		tr.DialContext = hardened.DialContext
		tr.DialTLS = nil
		tr.DialTLSContext = nil
		return tr
	}
	return hardened
}

// newHardenedHTTPClient constructs an *http.Client backed by a shared pooled *http.Transport
// (hardened via netguard.NewHardenedTransport with Proxy disabled and dial-time SSRF validation)
// and a CheckRedirect policy that caps redirects, validates each target via
// netguard.ValidateOutboundURL, and strips sensitive auth headers whenever a redirect
// crosses hosts/ports or changes scheme.
func newHardenedHTTPClient(timeout time.Duration, insecureSkipVerify bool, stripAcceptOnCrossHost bool) *http.Client {
	return &http.Client{
		Timeout:   timeout,
		Transport: getSharedTransport(insecureSkipVerify),
		CheckRedirect: func(nextReq *http.Request, via []*http.Request) error {
			if len(via) >= forgeMaxRedirects {
				return errors.New("stopped after 10 redirects")
			}
			if _, err := netguard.ValidateOutboundURL(nextReq.URL.String(), forgeURLPolicy); err != nil {
				return fmt.Errorf("redirect blocked: %w", err)
			}
			if len(via) > 0 {
				orig := via[0].URL
				prev := via[len(via)-1].URL
				if netguard.IsCrossHostOrDowngrade(orig, nextReq.URL) ||
					netguard.IsCrossHostOrDowngrade(prev, nextReq.URL) ||
					!strings.EqualFold(nextReq.URL.Scheme, orig.Scheme) ||
					!strings.EqualFold(nextReq.URL.Scheme, prev.Scheme) {
					nextReq.Header.Del("Authorization")
					nextReq.Header.Del("PRIVATE-TOKEN")
					nextReq.Header.Del("X-GitHub-Api-Version")
					nextReq.Header.Del("Cookie")
					if stripAcceptOnCrossHost {
						nextReq.Header.Del("Accept")
					}
				}
			}
			return nil
		},
	}
}
