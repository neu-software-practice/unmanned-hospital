package gateway

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"encoding/hex"
	"net"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bytedance/gopkg/cloud/metainfo"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	hertzconfig "github.com/cloudwego/hertz/pkg/common/config"
	"github.com/golang-jwt/jwt/v5"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/pkg/logx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/obs"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/trace"
	"golang.org/x/time/rate"
)

const (
	rolePatient       = "PATIENT"
	roleDoctor        = "DOCTOR"
	roleStaff         = "STAFF"
	roleScheduleAdmin = "SCHEDULE_ADMIN"
)

const (
	jsonBodyLimit       = 64 << 10
	mediaBodyLimit      = 6 << 20
	defaultRatePerSec   = 5
	defaultRateBurst    = 10
	defaultConsultSlots = 200
)

type Gateway struct {
	dispenserToken, labToken, pharmacyToken string
	clients                                 Clients
	triage                                  *triageUpstream
	scheduleAdmin                           *scheduleAdminAuth
	secret                                  []byte
	adminToken, dir                         string
	rateLimit                               rate.Limit
	rateBurst                               int
	slow                                    chan struct{}
	asyncOnce                               sync.Once
	asyncSem                                chan struct{}
	asyncWG                                 sync.WaitGroup
	limits                                  sync.Map
	sweep                                   atomic.Int64
}

func New(cfg config.GatewayConfig, clients Clients) *Gateway {
	triage := newTriageUpstream(cfg.TriageHTTPURL, cfg.TriageInternalToken)
	stationTokens := []string{cfg.DispenserToken, cfg.PharmacyToken, cfg.LabToken}
	for i, token := range stationTokens {
		if token != "" && (token == cfg.AdminToken || token == cfg.JWTSecret || token == cfg.TriageInternalToken || token == cfg.ScheduleAdminPasswordHash || slices.Contains(stationTokens[:i], token)) {
			panic("station credentials must be distinct from each other and from gateway credentials")
		}
	}
	perSec := cfg.RateLimitRate
	if perSec <= 0 {
		perSec = defaultRatePerSec
	}
	burst := cfg.RateLimitBurst
	if burst <= 0 {
		burst = defaultRateBurst
	}
	slots := cfg.ConsultMaxInFlight
	if slots <= 0 {
		slots = defaultConsultSlots
	}
	return &Gateway{
		clients:        clients,
		triage:         triage,
		scheduleAdmin:  newScheduleAdminAuth(cfg, triage),
		secret:         []byte(cfg.JWTSecret),
		adminToken:     cfg.AdminToken,
		dispenserToken: cfg.DispenserToken,
		labToken:       cfg.LabToken,
		pharmacyToken:  cfg.PharmacyToken,
		dir:            cfg.MediaDir,
		rateLimit:      rate.Limit(perSec),
		rateBurst:      burst,
		slow:           make(chan struct{}, slots),
		asyncSem:       make(chan struct{}, defaultAsyncSlots),
	}
}

func (g *Gateway) engine(addr string, extra ...hertzconfig.Option) *server.Hertz {
	opts := append([]hertzconfig.Option{
		server.WithHostPorts(addr),
		server.WithMaxRequestBodySize(mediaBodyLimit),
		server.WithDisablePreParseMultipartForm(true),
	}, extra...)
	h := server.New(opts...)
	h.Use(g.common)
	h.NoRoute(func(_ context.Context, c *app.RequestContext) { reply(c, errno.ErrNotFound, nil) })
	return h
}

func reply(c *app.RequestContext, e errno.Errno, data any) {
	status := e.HTTPStatus()
	if status == 429 && len(c.Response.Header.Peek("Retry-After")) == 0 {
		c.Header("Retry-After", "1")
	}
	c.Set("err_code", strconv.FormatInt(int64(e.Code), 10))
	id := c.GetString("request_id")
	if id == "" {
		id = rand.Text()
		c.Header("X-Request-ID", id)
	}
	c.JSON(status, map[string]any{"code": e.Code, "msg": e.Msg, "request_id": id, "data": data})
}

type claims struct {
	Role string `json:"role"`
	jwt.RegisteredClaims
}

func (g *Gateway) sign(role, id string) (string, error) {
	if id == "" || len(g.secret) == 0 {
		return "", errno.ErrInternal
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims{
		Role: role,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   id,
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(24 * time.Hour)),
		},
	}).SignedString(g.secret)
}

func (g *Gateway) parseJWT(header string, allowedRoles []string) (claims, bool) {
	token, ok := strings.CutPrefix(header, "Bearer ")
	if !ok || token == "" || len(g.secret) == 0 {
		return claims{}, false
	}
	var cl claims
	t, err := jwt.ParseWithClaims(token, &cl, func(*jwt.Token) (any, error) { return g.secret, nil },
		jwt.WithValidMethods([]string{"HS256"}), jwt.WithExpirationRequired())
	return cl, err == nil && t.Valid && cl.Subject != "" && slices.Contains(allowedRoles, cl.Role)
}

func (g *Gateway) validAdmin(header string) bool {
	token, ok := strings.CutPrefix(header, "Bearer ")
	return ok && token != "" && g.adminToken != "" && hmac.Equal([]byte(g.adminToken), []byte(token))
}

type bucket struct {
	lim  *rate.Limiter
	last atomic.Int64
}

// allow checks per-key rate limits, periodically sweeps idle buckets, and computes
// an accurate Retry-After header without consuming future tokens on rejection.
func (g *Gateway) allow(key string) (bool, string) {
	now := time.Now()
	nowUnix := now.Unix()
	v, ok := g.limits.Load(key)
	if !ok {
		b := &bucket{lim: rate.NewLimiter(g.rateLimit, g.rateBurst)}
		b.last.Store(nowUnix)
		v, _ = g.limits.LoadOrStore(key, b)
	}
	b := v.(*bucket)
	b.last.Store(nowUnix)
	if stamp := g.sweep.Load(); nowUnix-stamp >= 60 && g.sweep.CompareAndSwap(stamp, nowUnix) {
		g.limits.Range(func(k, v any) bool {
			if nowUnix-v.(*bucket).last.Load() > 120 {
				g.limits.CompareAndDelete(k, v)
			}
			return true
		})
	}
	if b.lim.AllowN(now, 1) {
		return true, ""
	}
	return false, retryAfterSeconds(b.lim, now)
}

func retryAfterSeconds(lim *rate.Limiter, now time.Time) string {
	if lim == nil {
		return "1"
	}
	res := lim.ReserveN(now, 1)
	delay := res.DelayFrom(now)
	res.CancelAt(now)
	if delay <= 0 {
		return "1"
	}
	secs := int64(delay / time.Second)
	if delay%time.Second != 0 {
		secs++
	}
	if secs < 1 {
		secs = 1
	}
	return strconv.FormatInt(secs, 10)
}

var requestID = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,128}$`)
var traceID = regexp.MustCompile(`^00-[0-9a-f]{32}-[0-9a-f]{16}-[0-9a-f]{2}$`)

func clientIPKey(c *app.RequestContext) string {
	addr := c.RemoteAddr().String()
	if host, _, err := net.SplitHostPort(addr); err == nil {
		return "ip:" + host
	}
	return "ip:" + addr
}

// common installs panic recovery, request/trace IDs, OTel spans, metainfo propagation,
// structured JSON access logging, and HTTP Prometheus metrics.
func (g *Gateway) common(ctx context.Context, c *app.RequestContext) {
	defer func() {
		if recover() != nil {
			c.Abort()
			reply(c, errno.ErrInternal, nil)
		}
	}()
	id := string(c.GetHeader("X-Request-ID"))
	if !requestID.MatchString(id) {
		id = rand.Text()
	}
	c.Set("request_id", id)
	c.Header("X-Request-ID", id)

	tp := string(c.GetHeader("traceparent"))
	if traceID.MatchString(tp) {
		ctx = obs.ExtractMap(ctx, map[string]string{"traceparent": tp})
	}
	route := c.FullPath()
	spanName := string(c.Method()) + " " + route
	if route == "" {
		spanName = string(c.Method()) + " unmatched"
	}
	ctx, span := otel.Tracer("gateway").Start(ctx, spanName, trace.WithSpanKind(trace.SpanKindServer))
	defer span.End()

	if injected := obs.InjectMap(ctx)["traceparent"]; traceID.MatchString(injected) {
		tp = injected
	} else if !traceID.MatchString(tp) {
		var buf [24]byte
		_, _ = rand.Read(buf[:])
		tp = "00-" + hex.EncodeToString(buf[:16]) + "-" + hex.EncodeToString(buf[16:]) + "-01"
	}

	ctx = logx.WithRequestID(ctx, id)
	ctx = metainfo.WithPersistentValues(ctx, "x-request-id", id, "traceparent", tp)
	start := time.Now()
	defer func() {
		elapsed := time.Since(start)
		status := c.Response.StatusCode()
		errCode := c.GetString("err_code")
		if errCode == "" {
			errCode = strconv.Itoa(status)
		}
		obs.ObserveHTTP(c.FullPath(), strconv.Itoa(status), elapsed)
		logx.Access(ctx, c.FullPath(), status, elapsed, c.GetString("role"), c.GetString("sub"), errCode)
	}()
	c.Next(ctx)
}

func maxBody(limit int) app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		if len(c.Request.Body()) > limit {
			c.Abort()
			reply(c, errno.ErrInvalidParam, nil)
			return
		}
		c.Next(ctx)
	}
}

func (g *Gateway) requireLoginReady(ctx context.Context, c *app.RequestContext) {
	if len(g.secret) == 0 {
		c.Abort()
		reply(c, errno.ErrInternal, nil)
		return
	}
	if ok, retryAfter := g.allow(clientIPKey(c)); !ok {
		obs.AddRateLimitRejected("rate")
		c.Header("Retry-After", retryAfter)
		c.Abort()
		reply(c, errno.ErrRateLimited, nil)
		return
	}
	c.Next(ctx)
}

func (g *Gateway) requireRoles(roles ...string) app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		identity, ok := g.parseJWT(string(c.GetHeader("Authorization")), roles)
		if !ok {
			c.Abort()
			c.Header("WWW-Authenticate", "Bearer")
			reply(c, errno.ErrUnauthorized, nil)
			return
		}
		if ok, retryAfter := g.allow(identity.Role + ":" + identity.Subject); !ok {
			obs.AddRateLimitRejected("rate")
			c.Header("Retry-After", retryAfter)
			c.Abort()
			reply(c, errno.ErrRateLimited, nil)
			return
		}
		c.Set("role", identity.Role)
		c.Set("sub", identity.Subject)
		ctx = metainfo.WithPersistentValue(ctx, "x-"+strings.ToLower(identity.Role)+"-id", identity.Subject)
		c.Next(ctx)
	}
}

func (g *Gateway) requireAdmin(ctx context.Context, c *app.RequestContext) {
	if !g.validAdmin(string(c.GetHeader("Authorization"))) {
		c.Abort()
		c.Header("WWW-Authenticate", "Bearer")
		reply(c, errno.ErrUnauthorized, nil)
		return
	}
	if ok, retryAfter := g.allow(clientIPKey(c)); !ok {
		obs.AddRateLimitRejected("rate")
		c.Header("Retry-After", retryAfter)
		c.Abort()
		reply(c, errno.ErrRateLimited, nil)
		return
	}
	c.Next(ctx)
}

// Each service reserves capacity for requests that can invoke its model.
func limitModelCalls(pool chan struct{}) app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		select {
		case pool <- struct{}{}:
			defer func() { <-pool }()
			c.Next(ctx)
		default:
			obs.AddRateLimitRejected("model_bulkhead")
			c.Abort()
			reply(c, errno.ErrRateLimited, nil)
		}
	}
}
