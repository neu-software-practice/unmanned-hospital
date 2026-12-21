package gateway

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"encoding/hex"
	"log"
	"net"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bytedance/gopkg/cloud/metainfo"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/time/rate"

	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

const (
	patient         = "PATIENT"
	doctor          = "DOCTOR"
	patientOrDoctor = "PATIENT|DOCTOR"
	admin           = "ADMIN"
)

type Gateway struct {
	clients         Clients
	secret          []byte
	adminToken, dir string
	slow            chan struct{}
	limits          sync.Map
	sweep           atomic.Int64
}

func New(cfg config.Config, clients Clients) *Gateway {
	return &Gateway{clients: clients, secret: []byte(cfg.JWTSecret), adminToken: cfg.AdminToken, dir: cfg.MediaDir, slow: make(chan struct{}, 200)}
}

func engine(addr string) *server.Hertz {
	h := server.New(server.WithHostPorts(addr), server.WithMaxRequestBodySize(6<<20), server.WithDisablePreParseMultipartForm(true))
	h.NoRoute(func(_ context.Context, c *app.RequestContext) { reply(c, errno.ErrNotFound, nil) })
	return h
}

func reply(c *app.RequestContext, e errno.Errno, data any) {
	status := 200
	if e.Code != 0 {
		status = int(e.Code / 100)
	}
	if status < 200 || status > 599 {
		status = 500
	}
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
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims{Role: role, RegisteredClaims: jwt.RegisteredClaims{Subject: id, ExpiresAt: jwt.NewNumericDate(time.Now().Add(24 * time.Hour))}}).SignedString(g.secret)
}
func (g *Gateway) authenticate(header, role string) (string, bool) {
	token, ok := strings.CutPrefix(header, "Bearer ")
	if !ok || token == "" {
		return "", false
	}
	if role == admin {
		return admin, g.adminToken != "" && hmac.Equal([]byte(g.adminToken), []byte(token))
	}
	if len(g.secret) == 0 {
		return "", false
	}
	var cl claims
	t, err := jwt.ParseWithClaims(token, &cl, func(*jwt.Token) (any, error) { return g.secret, nil }, jwt.WithValidMethods([]string{"HS256"}), jwt.WithExpirationRequired())
	return cl.Subject, err == nil && t.Valid && cl.Role == role && cl.Subject != ""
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

func (g *Gateway) guard(role string, slow, media bool, next app.HandlerFunc) app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		limit := 64 << 10
		if media {
			limit = 6 << 20
		}
		if len(c.Request.Body()) > limit {
			reply(c, errno.ErrInvalidParam, nil)
			return
		}
		defer func() {
			if recover() != nil {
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
			rand.Read(buf[:])
			trace = "00-" + hex.EncodeToString(buf[:16]) + "-" + hex.EncodeToString(buf[16:]) + "-01"
		}
		ctx = metainfo.WithPersistentValues(ctx, "x-request-id", id, "traceparent", trace)
		start := time.Now()
		defer func() {
			log.Printf("request_id=%s path=%s status=%d elapsed=%s", id, c.FullPath(), c.Response.StatusCode(), time.Since(start))
		}()
		key := "ip:" + c.RemoteAddr().String()
		if host, _, err := net.SplitHostPort(c.RemoteAddr().String()); err == nil {
			key = "ip:" + host
		}
		if role == patientOrDoctor {
			auth := string(c.GetHeader("Authorization"))
			var sub, matched string
			if s, ok := g.authenticate(auth, patient); ok {
				sub, matched = s, patient
			} else if s, ok := g.authenticate(auth, doctor); ok {
				sub, matched = s, doctor
			} else {
				reply(c, errno.ErrUnauthorized, nil)
				return
			}
			key = matched + ":" + sub
			c.Set("role", matched)
			c.Set("sub", sub)
			ctx = metainfo.WithPersistentValue(ctx, "x-"+strings.ToLower(matched)+"-id", sub)
		} else if role != "" {
			sub, ok := g.authenticate(string(c.GetHeader("Authorization")), role)
			if !ok {
				reply(c, errno.ErrUnauthorized, nil)
				return
			}
			if role != admin {
				key = role + ":" + sub
				c.Set("role", role)
				c.Set("sub", sub)
				ctx = metainfo.WithPersistentValue(ctx, "x-"+strings.ToLower(role)+"-id", sub)
			}
		} else if len(g.secret) == 0 {
			reply(c, errno.ErrInternal, nil)
			return
		}
		if !g.allow(key) {
			reply(c, errno.ErrRateLimited, nil)
			return
		}
		if slow {
			select {
			case g.slow <- struct{}{}:
				defer func() { <-g.slow }()
			default:
				reply(c, errno.ErrRateLimited, nil)
				return
			}
		}
		next(ctx, c)
	}
}
