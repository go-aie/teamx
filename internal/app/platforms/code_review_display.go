package platforms

import (
	"net/url"
	"strings"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
)

// ReviewLink is an ephemeral public projection, never an execution receipt.
type ReviewLink struct {
	Review      codeapi.ReviewRef `json:"review"`
	URL         string            `json:"url,omitempty"`
	Unavailable string            `json:"unavailable,omitempty"`
}

func (c *Catalog) ReviewLink(binding codeapi.ReviewBinding, ref codeapi.ReviewRef) ReviewLink {
	v := ReviewLink{Review: ref, Unavailable: "review_web_unavailable"}
	if ref.Provider != binding.Provider || ref.Instance != binding.Instance || ref.Scope != binding.Scope || ref.Repository != binding.Repository || ref.NativeID == "" {
		v.Unavailable = "review_source_mismatch"
		return v
	}
	source, ok := c.CodeReviews(binding.Provider)
	if !ok || source.ReviewURL == nil {
		return v
	}
	link := source.ReviewURL(ref)
	if link == "" {
		return v
	}
	u, err := url.Parse(link)
	base, baseErr := url.Parse(binding.Instance)
	// Display URLs cannot carry credentials, query tokens, fragments or change
	// the selected instance. The adapter owns the actual web route.
	if err != nil || baseErr != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Opaque != "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.ContainsAny(link, "\\\r\n\t") || u.Scheme != base.Scheme || u.Host != base.Host || base.User != nil || base.RawQuery != "" || base.Fragment != "" {
		v.Unavailable = "review_web_unsafe"
		return v
	}
	v.URL, v.Unavailable = u.String(), ""
	return v
}
