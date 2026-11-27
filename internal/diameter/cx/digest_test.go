// Added by itskimffs (2026-11), see NOTICE: SIP Digest for subscribers without a SIM.
// This file is part of vectorcore-hss, licensed under the Apache License,
// Version 2.0 (see LICENSE).

package cx

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/fiorix/go-diameter/v4/diam"
	"github.com/fiorix/go-diameter/v4/diam/avp"
	"github.com/fiorix/go-diameter/v4/diam/datatype"
	"github.com/fiorix/go-diameter/v4/diam/dict"
	"go.uber.org/zap"

	"github.com/svinson1121/vectorcore-hss/internal/config"
	"github.com/svinson1121/vectorcore-hss/internal/diameter/basedict"
	"github.com/svinson1121/vectorcore-hss/internal/models"
	"github.com/svinson1121/vectorcore-hss/internal/repository"
)

const (
	digestDomain = "ims.mnc001.mcc001.3gppnetwork.org"
	digestIMPI   = "15550100101@" + digestDomain
	digestIMPU   = "sip:+15550100101@" + digestDomain
	digestHA1    = "0123456789abcdef0123456789abcdef"
	akaIMSI      = "001010000000001"
)

type digestStore struct {
	repository.Repository
	subs  []*models.IMSSubscriber
	auc   *models.AUC
	scscf map[string]string
}

func (s *digestStore) GetIMSSubscriberByMSISDN(_ context.Context, msisdn string) (*models.IMSSubscriber, error) {
	for _, sub := range s.subs {
		if sub.MSISDN == msisdn {
			return sub, nil
		}
	}
	return nil, repository.ErrNotFound
}

func (s *digestStore) GetIMSSubscriberByIMSI(_ context.Context, imsi string) (*models.IMSSubscriber, error) {
	for _, sub := range s.subs {
		if sub.IMSI != nil && *sub.IMSI == imsi {
			return sub, nil
		}
	}
	return nil, repository.ErrNotFound
}

func (s *digestStore) GetAUCByIMSI(_ context.Context, imsi string) (*models.AUC, error) {
	if s.auc != nil && *s.auc.IMSI == imsi {
		return s.auc, nil
	}
	return nil, repository.ErrNotFound
}

func (s *digestStore) AtomicGetAndIncrementSQN(_ context.Context, _ int, delta int64) (*models.AUC, error) {
	before := *s.auc
	s.auc.SQN += delta
	return &before, nil
}

func (s *digestStore) UpdateIMSSCSCF(_ context.Context, msisdn string, u *repository.IMSSCSCFUpdate) error {
	if u.SCSCF != nil {
		s.scscf[msisdn] = *u.SCSCF
	}
	return nil
}

func digestHandler(t *testing.T) (*Handlers, *digestStore) {
	t.Helper()
	if err := basedict.Load(); err != nil {
		t.Fatal(err)
	}
	if err := LoadDict(); err != nil {
		t.Fatal(err)
	}
	imsi, impi, ha1 := akaIMSI, digestIMPI, digestHA1
	st := &digestStore{scscf: map[string]string{}, subs: []*models.IMSSubscriber{
		{MSISDN: "15550100003", IMSI: &imsi},
		{MSISDN: "15550100101", IMPI: &impi, DigestHA1: &ha1},
	}, auc: &models.AUC{AUCID: 1, Ki: "465b5ce8b199b49faa5f0a2ee238a6bc", OPc: "cd63cb71954a9f4e48a5994e37a02baf", AMF: "8000", IMSI: &imsi}}
	h := NewHandlers(&config.Config{HSS: config.HSSConfig{OriginHost: "hss.example.net", OriginRealm: "example.net", MCC: "001", MNC: "01"}}, st, zap.NewNop(), nil)
	return h, st
}

func onWire(t *testing.T, m *diam.Message) *diam.Message {
	t.Helper()
	var buf bytes.Buffer
	if _, err := m.WriteTo(&buf); err != nil {
		t.Fatalf("write: %v", err)
	}
	read, err := diam.ReadMessage(&buf, dict.Default)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	return read
}

func cxRequest(code uint32, impi, impu string) *diam.Message {
	m := diam.NewRequest(code, AppIDCx, dict.Default)
	m.NewAVP(avp.SessionID, avp.Mbit, 0, datatype.UTF8String("scscf.example.net;1;1"))
	m.NewAVP(avp.VendorSpecificApplicationID, avp.Mbit, 0, &diam.GroupedAVP{AVP: []*diam.AVP{
		diam.NewAVP(avp.AuthApplicationID, avp.Mbit, 0, datatype.Unsigned32(AppIDCx)),
		diam.NewAVP(avp.VendorID, avp.Mbit, 0, datatype.Unsigned32(Vendor3GPP)),
	}})
	m.NewAVP(avp.AuthSessionState, avp.Mbit, 0, datatype.Enumerated(1))
	m.NewAVP(avp.OriginHost, avp.Mbit, 0, datatype.DiameterIdentity("scscf.example.net"))
	m.NewAVP(avp.OriginRealm, avp.Mbit, 0, datatype.DiameterIdentity("example.net"))
	m.NewAVP(avp.DestinationRealm, avp.Mbit, 0, datatype.DiameterIdentity("example.net"))
	m.NewAVP(avp.UserName, avp.Mbit, 0, datatype.UTF8String(impi))
	m.NewAVP(avpPublicIdentity, avp.Mbit|avp.Vbit, Vendor3GPP, datatype.UTF8String(impu))
	return m
}

// marRequest is an S-CSCF's MAR with the given SIP-Authentication-Scheme.
func marRequest(impi, impu, scheme string) *diam.Message {
	m := cxRequest(303, impi, impu)
	m.NewAVP(avpSIPNumberAuthItems, avp.Mbit|avp.Vbit, Vendor3GPP, datatype.Unsigned32(1))
	m.NewAVP(avpSIPAuthDataItem, avp.Mbit|avp.Vbit, Vendor3GPP, &diam.GroupedAVP{AVP: []*diam.AVP{
		diam.NewAVP(avpSIPAuthenticationScheme, avp.Mbit|avp.Vbit, Vendor3GPP, datatype.UTF8String(scheme)),
	}})
	m.NewAVP(avpServerName, avp.Mbit|avp.Vbit, Vendor3GPP, datatype.UTF8String("sip:scscf.example.net:6060"))
	return m
}

func experimental(t *testing.T, ans *diam.Message) uint32 {
	t.Helper()
	a, err := ans.FindAVP(avp.ExperimentalResult, 0)
	if err != nil {
		return 0
	}
	for _, c := range a.Data.(*diam.GroupedAVP).AVP {
		if c.Code == avp.ExperimentalResultCode {
			return uint32(c.Data.(datatype.Unsigned32))
		}
	}
	return 0
}

func childAVP(g *diam.GroupedAVP, code uint32) *diam.AVP {
	for _, a := range g.AVP {
		if a.Code == code {
			return a
		}
	}
	return nil
}

func TestMARSIPDigest(t *testing.T) {
	h, _ := digestHandler(t)
	for _, scheme := range []string{"Digest-MD5", "SIP Digest", "unknown"} {
		ans, err := h.MAR(nil, onWire(t, marRequest(digestIMPI, digestIMPU, scheme)))
		if err != nil {
			t.Fatalf("%s: %v", scheme, err)
		}
		ans = onWire(t, ans)
		if rc, err := ans.FindAVP(avp.ResultCode, 0); err != nil || rc.Data.(datatype.Unsigned32) != diam.Success {
			t.Fatalf("%s: Result-Code %v %v", scheme, rc, err)
		}
		item, err := ans.FindAVP(avpSIPAuthDataItem, Vendor3GPP)
		if err != nil {
			t.Fatal(err)
		}
		g := item.Data.(*diam.GroupedAVP)
		if s := childAVP(g, avpSIPAuthenticationScheme); s == nil || string(s.Data.(datatype.UTF8String)) != "SIP Digest" {
			t.Fatalf("%s: scheme %v", scheme, s)
		}
		if childAVP(g, avpSIPAuthenticate) != nil || childAVP(g, avpConfidentialityKey) != nil {
			t.Errorf("%s: AKA AVPs in a SIP Digest answer", scheme)
		}
		da := childAVP(g, avpSIPDigestAuthenticate)
		if da == nil {
			t.Fatalf("%s: no SIP-Digest-Authenticate", scheme)
		}
		want := map[uint32]string{avpDigestRealm: digestDomain, avpDigestAlgorithm: "MD5", avpDigestQoP: "auth", avpDigestHA1: digestHA1}
		for code, v := range want {
			a := childAVP(da.Data.(*diam.GroupedAVP), code)
			if a == nil || a.VendorID != 0 || string(a.Data.(datatype.UTF8String)) != v {
				t.Errorf("%s: AVP %d = %v, want %q", scheme, code, a, v)
			}
		}
	}
}

// Someone else's private identity, or an AKA scheme, gets no HA1.
func TestMARSIPDigestRefused(t *testing.T) {
	h, _ := digestHandler(t)
	for name, tc := range map[string]struct {
		impi, scheme string
		want         uint32
	}{
		"other IMPI": {akaIMSI + "@" + digestDomain, "Digest-MD5", DiameterErrorIdentitiesNotMatch},
		"AKA scheme": {digestIMPI, "Digest-AKAv1-MD5", DiameterErrorAuthSchemeNotSupported},
	} {
		ans, _ := h.MAR(nil, onWire(t, marRequest(tc.impi, digestIMPU, tc.scheme)))
		ans = onWire(t, ans)
		if got := experimental(t, ans); got != tc.want {
			t.Errorf("%s: %d, want %d", name, got, tc.want)
		}
		if _, err := ans.FindAVP(avpSIPAuthDataItem, Vendor3GPP); err == nil {
			t.Errorf("%s: an auth item in a refusal", name)
		}
	}
}

// A phone with a SIM keeps AKA.
func TestMARAKAUnchanged(t *testing.T) {
	h, _ := digestHandler(t)
	ans, err := h.MAR(nil, onWire(t, marRequest(akaIMSI+"@"+digestDomain, "sip:+15550100003@"+digestDomain, "Digest-AKAv1-MD5")))
	if err != nil {
		t.Fatal(err)
	}
	ans = onWire(t, ans)
	item, err := ans.FindAVP(avpSIPAuthDataItem, Vendor3GPP)
	if err != nil {
		t.Fatal(err)
	}
	g := item.Data.(*diam.GroupedAVP)
	if s := childAVP(g, avpSIPAuthenticationScheme); s == nil || string(s.Data.(datatype.UTF8String)) != "Digest-AKAv1-MD5" {
		t.Fatalf("scheme %v", s)
	}
	if a := childAVP(g, avpSIPAuthenticate); a == nil || len(a.Data.(datatype.OctetString)) != 32 {
		t.Fatalf("SIP-Authenticate %v", a)
	}
}

func TestUARSIPDigestIdentities(t *testing.T) {
	h, _ := digestHandler(t)
	uar := func(impi string) *diam.Message {
		m := cxRequest(300, impi, digestIMPU)
		m.NewAVP(avp.VisitedNetworkIdentifier, avp.Mbit|avp.Vbit, Vendor3GPP, datatype.OctetString(digestDomain))
		ans, _ := h.UAR(nil, onWire(t, m))
		return onWire(t, ans)
	}
	if got := experimental(t, uar(digestIMPI)); got == DiameterErrorIdentitiesNotMatch || got == DiameterErrorUserUnknown {
		t.Fatalf("own IMPI: %d", got)
	}
	if got := experimental(t, uar(akaIMSI+"@"+digestDomain)); got != DiameterErrorIdentitiesNotMatch {
		t.Fatalf("other IMPI: %d, want %d", got, DiameterErrorIdentitiesNotMatch)
	}
}

// The SAR finds the SIP Digest subscriber by its IMPI, and the user data carries that IMPI.
func TestSARSIPDigest(t *testing.T) {
	h, st := digestHandler(t)
	m := cxRequest(301, digestIMPI, digestIMPU)
	m.NewAVP(avpServerName, avp.Mbit|avp.Vbit, Vendor3GPP, datatype.UTF8String("sip:scscf.example.net:6060"))
	m.NewAVP(avpServerAssignmentType, avp.Mbit|avp.Vbit, Vendor3GPP, datatype.Enumerated(SATRegistration))
	ans, err := h.SAR(nil, onWire(t, m))
	if err != nil {
		t.Fatal(err)
	}
	ans = onWire(t, ans)
	ud, err := ans.FindAVP(avpUserData, Vendor3GPP)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(ud.Data.(datatype.OctetString)), "<PrivateID>"+digestIMPI+"</PrivateID>") {
		t.Fatalf("user data: %s", ud.Data)
	}
	if st.scscf["15550100101"] != "sip:scscf.example.net:6060" {
		t.Fatalf("S-CSCF not stored: %v", st.scscf)
	}
}
