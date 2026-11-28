package rx

import (
	"fmt"

	"github.com/fiorix/go-diameter/v4/diam"
	"github.com/fiorix/go-diameter/v4/diam/avp"
	"github.com/fiorix/go-diameter/v4/diam/datatype"
	"go.uber.org/zap"
)

const (
	cmdASR = uint32(274) // Abort-Session (RFC 6733 §8.5, TS 29.214)

	avpAbortCause = uint32(500)

	// Abort-Cause values (TS 29.214 §5.3.1)
	AbortCauseBearerReleased = 0
)

// GxSessionEnded aborts every Rx session bound to an IP-CAN session that has
// ended (TS 29.213, TS 29.214): the PCRF sends the AF an
// ASR with Abort-Cause BEARER_RELEASED, and the AF answers and ends the
// session with an STR. The Rx session is forgotten here, as its PCC rules
// went with the Gx session, so the STR that follows removes nothing.
func (h *Handlers) GxSessionEnded(gxSessionID string) {
	type ended struct {
		id   string
		sess *rxSession
	}
	var list []ended
	h.mu.Lock()
	for id, sess := range h.sessions {
		if sess.gxSessionID == gxSessionID {
			list = append(list, ended{id, sess})
			delete(h.sessions, id)
		}
	}
	h.mu.Unlock()

	for _, e := range list {
		if err := h.sendASR(e.id, e.sess); err != nil {
			h.log.Warn("rx: ASR not sent", zap.String("session", e.id), zap.Error(err))
			continue
		}
		h.log.Info("rx: ASR sent, IP-CAN session ended",
			zap.String("session", e.id), zap.String("af", e.sess.afHost))
	}
}

// sendASR sends the AF an Abort-Session-Request for one Rx session.
func (h *Handlers) sendASR(sessionID string, sess *rxSession) error {
	if sess.afHost == "" {
		return fmt.Errorf("no AF Origin-Host for the session")
	}
	conn, ok := h.peers.GetConn(sess.afHost)
	if !ok {
		return fmt.Errorf("AF peer %q not connected", sess.afHost)
	}
	_, err := h.buildASR(sessionID, sess).WriteTo(conn)
	return err
}

// buildASR is the Rx Abort-Session-Request (TS 29.214).
func (h *Handlers) buildASR(sessionID string, sess *rxSession) *diam.Message {
	msg := diam.NewRequest(cmdASR, AppIDRx, nil)
	msg.Header.CommandFlags |= diam.ProxiableFlag
	msg.NewAVP(avp.SessionID, avp.Mbit, 0, datatype.UTF8String(sessionID))
	msg.NewAVP(avp.OriginHost, avp.Mbit, 0, datatype.DiameterIdentity(h.originHost))
	msg.NewAVP(avp.OriginRealm, avp.Mbit, 0, datatype.DiameterIdentity(h.originRealm))
	if sess.afRealm != "" {
		msg.NewAVP(avp.DestinationRealm, avp.Mbit, 0, datatype.DiameterIdentity(sess.afRealm))
	}
	msg.NewAVP(avp.DestinationHost, avp.Mbit, 0, datatype.DiameterIdentity(sess.afHost))
	msg.NewAVP(avp.AuthApplicationID, avp.Mbit, 0, datatype.Unsigned32(AppIDRx))
	msg.NewAVP(avpAbortCause, avp.Mbit|avp.Vbit, Vendor3GPP, datatype.Enumerated(AbortCauseBearerReleased))
	return msg
}

// ASA logs the AF's answer to an ASR.
func (h *Handlers) ASA(conn diam.Conn, msg *diam.Message) {
	var sid string
	if a, err := msg.FindAVP(avp.SessionID, 0); err == nil {
		sid = string(a.Data.(datatype.UTF8String))
	}
	var rc uint32
	if a, err := msg.FindAVP(avp.ResultCode, 0); err == nil {
		rc = uint32(a.Data.(datatype.Unsigned32))
	}
	h.log.Debug("rx: ASA", zap.String("session", sid), zap.Uint32("result", rc),
		zap.String("peer", conn.RemoteAddr().String()))
}
