package gx

import (
	"time"

	"github.com/fiorix/go-diameter/v4/diam"
	"github.com/svinson1121/vectorcore-hss/internal/config"
	"github.com/svinson1121/vectorcore-hss/internal/geored"
	"github.com/svinson1121/vectorcore-hss/internal/repository"
	"go.uber.org/zap"
)

// PeerLookup lets Gx find active peer connections.
type PeerLookup interface {
	GetConn(originHost string) (diam.Conn, bool)
}

type Handlers struct {
	store       repository.Repository
	log         *zap.Logger
	originHost  string
	originRealm string
	peers       PeerLookup
	pub         geored.TypedPublisher
	tftHandling string
	// timeout bounds the database context deadline for each CCR handler
	// call. Configurable via hss.Timeouts.GxSeconds.
	timeout time.Duration
	// onSessionEnd runs after a CCR-T, with the ended Gx session's Session-Id,
	// so Rx can abort the AF sessions bound to it.
	onSessionEnd func(gxSessionID string)
}

func NewHandlers(cfg *config.Config, store repository.Repository, log *zap.Logger, peers PeerLookup) *Handlers {
	timeout := time.Duration(cfg.Timeouts.GxSeconds) * time.Second
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	return &Handlers{
		store:       store,
		log:         log,
		originHost:  cfg.HSS.OriginHost,
		originRealm: cfg.HSS.OriginRealm,
		peers:       peers,
		pub:         geored.NoopTypedPublisher{},
		tftHandling: cfg.PCRF.TFTHandling,
		timeout:     timeout,
	}
}

// WithOnSessionEnd sets what runs when an IP-CAN session ends (CCR-T).
func (h *Handlers) WithOnSessionEnd(f func(gxSessionID string)) *Handlers {
	h.onSessionEnd = f
	return h
}

// WithGeored attaches a GeoRed publisher to the Gx handler.
func (h *Handlers) WithGeored(pub geored.TypedPublisher) *Handlers {
	h.pub = pub
	return h
}
