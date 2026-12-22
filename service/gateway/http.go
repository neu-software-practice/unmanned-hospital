package gateway

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"encoding/hex"
	"log"
	"net"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bytedance/gopkg/cloud/metainfo"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/golang-jwt/jwt/v5"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"golang.org/x/time/rate"
)

const (
	rolePatient       = "PATIENT"
	roleDoctor        = "DOCTOR"
	roleScheduleAdmin = "SCHEDULE_ADMIN"
)

const (
	jsonBodyLimit  = 64 << 10
	mediaBodyLimit = 6 << 20
)

type Gateway struct {
	clients         Clients
	triage          *triageUpstream
	scheduleAdmin   *scheduleAdminAuth
	secret          []byte
	adminToken, dir string
	slow            chan struct{}
	limits          sync.Map
	sweep           atomic.Int64
}

func New(cfg config.GatewayConfig, clients Clients) *Gateway {
	triage := newTriageUpstream(cfg.TriageHTTPURL, cfg.TriageInternalToken)
	return &Gateway{
		clients:       clients,
		triage:        triage,
		scheduleAdmin: newScheduleAdminAuth(cfg, triage),
		secret:        []byte(cfg.JWTSecret),
		adminToken:    cfg.AdminToken,
		dir:           cfg.MediaDir,
		slow:          make(chan struct{}, 200),
	}
}

func (g *Gateway) engine(addr string) *server.Hertz {
	h := server.New(
		server.WithHostPorts(addr),
		server.WithMaxRequestBodySize(mediaBodyLimit),
		server.WithDisablePreParseMultipartForm(true),
	)
	h.Use(g.common)
	h.NoRoute(func(_ context.Context, c *app.RequestContext) { reply(c, errno.ErrNotFound, nil) })
	return h
}

func reply(c *app.RequestContext, e errno.Errno, data any) {
	status := e.HTTPStatus()
	if status == 429 {
		c.Header("Retry-After", "1")
	}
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

func (g *Gateway) allow(key string) bool {
	now := time.Now().Unix()
	v, ok := g.limits.Load(key)
	if !ok {
		b := &bucket{lim: rate.NewLimiter(5, 10)}
		b.last.Store(now)
		v, _ = g.limits.LoadOrStore(key, b)
	}
	b := v.(*bucket)
	b.last.Store(now)
	if stamp := g.sweep.Load(); now-stamp >= 60 && g.sweep.CompareAndSwap(stamp, now) {
		g.limits.Range(func(k, v any) bool {
			if now-v.(*bucket).last.Load() > 120 {
				g.limits.CompareAndDelete(k, v)
			}
			return true
		})
	}
	return b.lim.Allow()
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

// common installs panic recovery, request/trace IDs, metainfo propagation, and access logging.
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
	trace := string(c.GetHeader("traceparent"))
	if !traceID.MatchString(trace) {
		var buf [24]byte
		_, _ = rand.Read(buf[:])
		trace = "00-" + hex.EncodeToString(buf[:16]) + "-" + hex.EncodeToString(buf[16:]) + "-01"
	}
	ctx = metainfo.WithPersistentValues(ctx, "x-request-id", id, "traceparent", trace)
	start := time.Now()
	defer func() {
		log.Printf("request_id=%s path=%s status=%d elapsed=%s", id, c.FullPath(), c.Response.StatusCode(), time.Since(start))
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
	if !g.allow(clientIPKey(c)) {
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
		if !g.allow(identity.Role + ":" + identity.Subject) {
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
	if !g.allow(clientIPKey(c)) {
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
			c.Abort()
			reply(c, errno.ErrRateLimited, nil)
		}
	}
}
