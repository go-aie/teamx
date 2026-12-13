package browser

import (
	"net"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/computer"
)

func TestTimedConsentBoundaries(t *testing.T) {
	for _, mode := range []string{"same", "session", "site", "member", "lease", "epoch", "settings", "contract", "write", "download", "write_download", "expired", "disconnected", "revoked"} {
		t.Run(mode, func(t *testing.T) {
			b := computer.Binding{Service: "service", Lease: "1"}
			b.Member.MembershipID = "member"
			c, other := net.Pipe()
			defer other.Close()
			p := newPort(c, b, "session", "https://example.org", "contract")
			defer p.Close()
			p.deadline = time.Now().Add(time.Minute)
			a := &Consent{idle: p}
			session, site, contract, access := p.session, p.site, p.contract, "read"
			switch mode {
			case "session":
				session += "2"
			case "site":
				site += ":8443"
			case "member":
				b.Member.MembershipID += "2"
			case "lease":
				b.Lease += "2"
			case "epoch":
				b.Service += "2"
			case "settings":
				b.Admission.Member++
			case "contract":
				contract += "2"
			case "write", "download", "write_download":
				access = mode
			case "expired":
				p.deadline = time.Now().Add(-time.Second)
			case "disconnected":
				other.Close()
				<-p.done
			case "revoked":
				a.Revoke()
			}
			got, _ := a.take(b, session, site, contract, access)
			if (got != nil) != (mode == "same") {
				t.Fatal("unexpected consent reuse")
			}
			if again, _ := a.take(p.binding, p.session, p.site, p.contract, "read"); again != nil {
				t.Fatal("consent still available after handoff or rejection")
			}
		})
	}
}
