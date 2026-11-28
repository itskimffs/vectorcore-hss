package rx

import (
	"testing"

	"github.com/fiorix/go-diameter/v4/diam"
	"github.com/fiorix/go-diameter/v4/diam/avp"
	"github.com/fiorix/go-diameter/v4/diam/datatype"
	"go.uber.org/zap"
)

type hostPeers struct{ hosts []string }

func (p *hostPeers) GetConn(host string) (diam.Conn, bool) {
	p.hosts = append(p.hosts, host)
	return nil, false
}

func asrHandlers(peers PeerLookup) *Handlers {
	return &Handlers{log: zap.NewNop(), originHost: "pcrf.example.org", originRealm: "example.org",
		peers: peers, sessions: map[string]*rxSession{}}
}

// TestGxSessionEndedAbortsBoundSessions: a CCR-T aborts the Rx sessions on that
// Gx session, and only those.
func TestGxSessionEndedAbortsBoundSessions(t *testing.T) {
	peers := &hostPeers{}
	h := asrHandlers(peers)
	h.sessions["reg"] = &rxSession{gxSessionID: "gx-1", afHost: "af.example.org", afRealm: "example.org"}
	h.sessions["call"] = &rxSession{gxSessionID: "gx-1", afHost: "af.example.org", afRealm: "example.org"}
	h.sessions["other"] = &rxSession{gxSessionID: "gx-2", afHost: "af.example.org", afRealm: "example.org"}

	h.GxSessionEnded("gx-1")

	if len(peers.hosts) != 2 || peers.hosts[0] != "af.example.org" || peers.hosts[1] != "af.example.org" {
		t.Errorf("ASR lookups %v, want two to af.example.org", peers.hosts)
	}
	if _, ok := h.sessions["other"]; !ok || len(h.sessions) != 1 {
		t.Errorf("sessions left %v, want only the other Gx session's", h.sessions)
	}
}

// TestBuildASR: the Rx ASR, with Abort-Cause BEARER_RELEASED.
func TestBuildASR(t *testing.T) {
	h := asrHandlers(&hostPeers{})
	msg := h.buildASR("reg", &rxSession{afHost: "af.example.org", afRealm: "example.org"})
	if msg.Header.CommandCode != cmdASR || msg.Header.ApplicationID != AppIDRx ||
		msg.Header.CommandFlags&diam.RequestFlag == 0 {
		t.Fatalf("header %+v, want an Rx ASR request", msg.Header)
	}
	want := map[uint32]string{avp.SessionID: "reg", avp.DestinationHost: "af.example.org",
		avp.DestinationRealm: "example.org", avp.OriginHost: "pcrf.example.org"}
	for code, v := range want {
		a, err := msg.FindAVP(code, 0)
		if err != nil {
			t.Errorf("AVP %d missing", code)
			continue
		}
		var got string
		switch d := a.Data.(type) {
		case datatype.UTF8String:
			got = string(d)
		case datatype.DiameterIdentity:
			got = string(d)
		}
		if got != v {
			t.Errorf("AVP %d is %q, want %q", code, got, v)
		}
	}
	var cause *diam.AVP
	for _, a := range msg.AVP {
		if a.Code == avpAbortCause && a.VendorID == Vendor3GPP {
			cause = a
		}
	}
	if cause == nil || cause.Data.(datatype.Enumerated) != AbortCauseBearerReleased {
		t.Errorf("Abort-Cause %v, want BEARER_RELEASED", cause)
	}
}
