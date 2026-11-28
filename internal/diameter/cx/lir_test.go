package cx

import (
	"context"
	"testing"

	"github.com/fiorix/go-diameter/v4/diam"
	"github.com/fiorix/go-diameter/v4/diam/avp"
	"github.com/fiorix/go-diameter/v4/diam/datatype"
	"go.uber.org/zap"

	"github.com/svinson1121/vectorcore-hss/internal/config"
	"github.com/svinson1121/vectorcore-hss/internal/models"
	"github.com/svinson1121/vectorcore-hss/internal/repository"
)

type lirStore struct {
	digestStore
	ifc *models.IFCProfile
}

func (s *lirStore) GetIFCProfileByID(_ context.Context, id int) (*models.IFCProfile, error) {
	if s.ifc == nil || s.ifc.IFCProfileID != id {
		return nil, repository.ErrNotFound
	}
	return s.ifc, nil
}

const unregisteredIFC = `<InitialFilterCriteria><Priority>1</Priority><TriggerPoint><ConditionTypeCNF>0</ConditionTypeCNF>
<SPT><ConditionNegated>0</ConditionNegated><Group>0</Group><SessionCase> 2 </SessionCase></SPT></TriggerPoint>
<ApplicationServer><ServerName>sip:as.example.net</ServerName><DefaultHandling>0</DefaultHandling></ApplicationServer></InitialFilterCriteria>`

const registeredOnlyIFC = `<InitialFilterCriteria><Priority>1</Priority><TriggerPoint><ConditionTypeCNF>0</ConditionTypeCNF>
<SPT><ConditionNegated>0</ConditionNegated><Group>0</Group><SessionCase>1</SessionCase></SPT></TriggerPoint>
<ApplicationServer><ServerName>sip:as.example.net</ServerName><DefaultHandling>0</DefaultHandling></ApplicationServer></InitialFilterCriteria>`

func lirHandler(t *testing.T, scscf *string, ifcXML string) *Handlers {
	t.Helper()
	digestHandler(t) // loads the dictionaries
	id := 1
	st := &lirStore{digestStore: digestStore{scscf: map[string]string{}, subs: []*models.IMSSubscriber{
		{MSISDN: "15550100001", SCSCF: scscf, IFCProfileID: &id},
	}}}
	if ifcXML != "" {
		st.ifc = &models.IFCProfile{IFCProfileID: id, XMLData: ifcXML}
	}
	return NewHandlers(&config.Config{HSS: config.HSSConfig{OriginHost: "hss.example.net", OriginRealm: "example.net",
		MCC: "001", MNC: "01", SCSCFPool: []string{"sip:scscf.example.net:6060"}}}, st, zap.NewNop(), nil)
}

func lir(t *testing.T, h *Handlers) *diam.Message {
	t.Helper()
	ans, err := h.LIR(nil, cxRequest(302, "", "sip:+15550100001@example.net"))
	if err != nil {
		t.Fatal(err)
	}
	return onWire(t, ans)
}

func resultCode(ans *diam.Message) uint32 {
	if a, err := ans.FindAVP(avp.ResultCode, 0); err == nil {
		return uint32(a.Data.(datatype.Unsigned32))
	}
	return 0
}

// TestLIRRegistered: a registered identity gets its S-CSCF.
func TestLIRRegistered(t *testing.T) {
	name := "sip:scscf.example.net:6060"
	ans := lir(t, lirHandler(t, &name, unregisteredIFC))
	if resultCode(ans) != diam.Success {
		t.Errorf("Result-Code %d, want success", resultCode(ans))
	}
	if a, err := ans.FindAVP(avpServerName, Vendor3GPP); err != nil || string(a.Data.(datatype.UTF8String)) != name {
		t.Errorf("Server-Name %v, want %s", a, name)
	}
}

// TestLIRUnregisteredService: not registered, with an iFC for the unregistered
// case: DIAMETER_UNREGISTERED_SERVICE and Server-Capabilities that name the
// pool's S-CSCF, never an empty group.
func TestLIRUnregisteredService(t *testing.T) {
	empty := ""
	for _, scscf := range []*string{nil, &empty} {
		ans := lir(t, lirHandler(t, scscf, unregisteredIFC))
		if got := experimental(t, ans); got != DiameterUnregisteredService {
			t.Errorf("Experimental-Result %d, want %d", got, DiameterUnregisteredService)
		}
		caps, err := ans.FindAVP(avpServerCapabilities, Vendor3GPP)
		if err != nil {
			t.Fatal("no Server-Capabilities")
		}
		name := childAVP(caps.Data.(*diam.GroupedAVP), avpServerName)
		if name == nil || string(name.Data.(datatype.UTF8String)) != "sip:scscf.example.net:6060" {
			t.Errorf("Server-Capabilities %v, want the pool's Server-Name", caps)
		}
		for _, a := range ans.AVP {
			if a.Code == avpServerName {
				t.Error("a top-level Server-Name for an unregistered identity")
			}
		}
	}
}

// TestLIRNotRegistered: not registered and no iFC for the unregistered case:
// DIAMETER_ERROR_IDENTITY_NOT_REGISTERED.
func TestLIRNotRegistered(t *testing.T) {
	for _, ifc := range []string{registeredOnlyIFC, ""} {
		ans := lir(t, lirHandler(t, nil, ifc))
		if got := experimental(t, ans); got != DiameterErrorIdentityNotRegistered {
			t.Errorf("Experimental-Result %d, want %d", got, DiameterErrorIdentityNotRegistered)
		}
	}
}
