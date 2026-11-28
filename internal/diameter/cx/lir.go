package cx

import (
	"context"
	"regexp"
	"time"

	"github.com/fiorix/go-diameter/v4/diam"
	"github.com/fiorix/go-diameter/v4/diam/avp"
	"github.com/fiorix/go-diameter/v4/diam/datatype"
	"go.uber.org/zap"

	"github.com/svinson1121/vectorcore-hss/internal/diameter/avputil"
	"github.com/svinson1121/vectorcore-hss/internal/models"
	"github.com/svinson1121/vectorcore-hss/internal/repository"
)

func (h *Handlers) LIR(conn diam.Conn, msg *diam.Message) (*diam.Message, error) {
	var lir LIR
	if err := msg.Unmarshal(&lir); err != nil {
		h.log.Error("cx: LIR unmarshal failed", zap.Error(err))
		return avputil.ConstructFailureAnswer(msg, "", h.originHost, h.originRealm, diam.UnableToComply), err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	identity := normalizeMSISDN(string(lir.PublicIdentity))

	// Try MSISDN first, then IMSI.
	sub, err := h.store.GetIMSSubscriberByMSISDN(ctx, identity)
	if err == repository.ErrNotFound {
		sub, err = h.store.GetIMSSubscriberByIMSI(ctx, identity)
	}
	if err == repository.ErrNotFound {
		h.log.Warn("cx: LIR unknown identity", zap.String("identity", identity))
		return avputil.ConstructFailureAnswer(msg, lir.SessionID, h.originHost, h.originRealm, DiameterErrorUserUnknown), nil
	}
	if err != nil {
		return avputil.ConstructFailureAnswer(msg, lir.SessionID, h.originHost, h.originRealm, diam.UnableToComply), err
	}

	ans := buildCxAnswer(msg, lir.SessionID, h.originHost, h.originRealm)

	// Registered: the S-CSCF that serves it (TS 29.228 §6.1.4.1).
	if sub.SCSCF != nil && *sub.SCSCF != "" {
		h.log.Debug("cx: LIR success", zap.String("identity", identity))
		ans.NewAVP(avpServerName, avp.Mbit|avp.Vbit, Vendor3GPP, datatype.UTF8String(*sub.SCSCF))
		ans.NewAVP(avp.ResultCode, avp.Mbit, 0, datatype.Unsigned32(diam.Success))
		return ans, nil
	}

	// Not registered, and no services for the unregistered state: the I-CSCF
	// rejects the request.
	if !h.hasUnregisteredServices(ctx, sub) {
		h.log.Debug("cx: LIR identity not registered", zap.String("identity", identity))
		return avputil.ConstructFailureAnswer(msg, lir.SessionID, h.originHost, h.originRealm, DiameterErrorIdentityNotRegistered), nil
	}

	// Not registered, with services for the unregistered state: the I-CSCF
	// selects an S-CSCF from the capabilities, which runs those services
	// (DIAMETER_UNREGISTERED_SERVICE). The S-CSCF names from the pool go in
	// Server-Capabilities, so the group is never empty: an empty grouped AVP
	// is dropped by some Diameter stacks, and the request then times out.
	h.log.Debug("cx: LIR unregistered service", zap.String("identity", identity))
	ans.NewAVP(avpServerCapabilities, avp.Mbit|avp.Vbit, Vendor3GPP, &diam.GroupedAVP{AVP: h.poolServerNames()})
	ans.NewAVP(avp.ExperimentalResult, avp.Mbit, 0, &diam.GroupedAVP{AVP: []*diam.AVP{
		diam.NewAVP(avp.VendorID, avp.Mbit, 0, datatype.Unsigned32(Vendor3GPP)),
		diam.NewAVP(avp.ExperimentalResultCode, avp.Mbit, 0, datatype.Unsigned32(DiameterUnregisteredService)),
	}})
	return ans, nil
}

// unregisteredCase matches an iFC trigger for the terminating, unregistered
// session case (SessionCase 2, TS 29.228 Annex B).
var unregisteredCase = regexp.MustCompile(`<SessionCase>\s*2\s*</SessionCase>`)

// hasUnregisteredServices reports whether the subscriber's iFCs have a trigger
// for the terminating unregistered session case.
func (h *Handlers) hasUnregisteredServices(ctx context.Context, sub *models.IMSSubscriber) bool {
	if sub.IFCProfileID == nil {
		return false
	}
	ifc, err := h.store.GetIFCProfileByID(ctx, *sub.IFCProfileID)
	if err != nil || ifc == nil {
		return false
	}
	return unregisteredCase.MatchString(ifc.XMLData)
}

// poolServerNames is the S-CSCF pool as Server-Name AVPs for Server-Capabilities.
func (h *Handlers) poolServerNames() []*diam.AVP {
	names := make([]*diam.AVP, 0, len(h.scscfPool))
	for _, name := range h.scscfPool {
		names = append(names, diam.NewAVP(avpServerName, avp.Mbit|avp.Vbit, Vendor3GPP, datatype.UTF8String(name)))
	}
	return names
}
