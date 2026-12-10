package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"

	"github.com/orbito/api-go/internal/middleware"
)

type requestMetaKeyType struct{}

var requestMetaKey = requestMetaKeyType{}

// RequestMetadata captures client device/network metadata for login session records.
type RequestMetadata struct {
	UserAgent  string
	DeviceName string
	IPAddress  string
}

// WithRequestMeta attaches parsed RequestMetadata to context.
func WithRequestMeta(ctx context.Context, meta RequestMetadata) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, requestMetaKey, meta)
}

// GetRequestMeta retrieves RequestMetadata from context.
func GetRequestMeta(ctx context.Context) RequestMetadata {
	if ctx == nil {
		return RequestMetadata{}
	}
	if meta, ok := ctx.Value(requestMetaKey).(RequestMetadata); ok {
		return meta
	}
	return RequestMetadata{}
}

// ExtractRequestMetadata extracts normalized User-Agent, DeviceName, and IP address from an HTTP request.
func ExtractRequestMetadata(r *http.Request) RequestMetadata {
	if r == nil {
		return RequestMetadata{}
	}
	ua := strings.TrimSpace(r.UserAgent())
	if len(ua) > 512 {
		ua = ua[:512]
	}
	return RequestMetadata{
		UserAgent:  ua,
		DeviceName: ParseDeviceName(ua),
		IPAddress:  middleware.ExtractClientIP(r),
	}
}

// ParseDeviceName derives a human-readable browser/platform label from a User-Agent string.
func ParseDeviceName(userAgent string) string {
	ua := strings.ToLower(strings.TrimSpace(userAgent))
	if ua == "" {
		return "Unknown device"
	}

	browser := detectBrowser(ua)
	osName := detectOS(ua)
	if browser != "" && osName != "" {
		return browser + " on " + osName
	}
	if browser != "" {
		return browser
	}
	if osName != "" {
		return "Device on " + osName
	}
	return "Unknown device"
}

func detectBrowser(ua string) string {
	switch {
	case strings.Contains(ua, "edg/") || strings.Contains(ua, "edge/"):
		return "Edge"
	case strings.Contains(ua, "opr/") || strings.Contains(ua, "opera"):
		return "Opera"
	case strings.Contains(ua, "chrome/") || strings.Contains(ua, "crios/"):
		return "Chrome"
	case strings.Contains(ua, "firefox/") || strings.Contains(ua, "fxios/"):
		return "Firefox"
	case strings.Contains(ua, "safari/") && !strings.Contains(ua, "chrome"):
		return "Safari"
	case strings.Contains(ua, "postmanruntime"):
		return "Postman"
	case strings.Contains(ua, "curl/"):
		return "curl"
	case strings.Contains(ua, "playwright"):
		return "Playwright"
	default:
		return ""
	}
}

func detectOS(ua string) string {
	switch {
	case strings.Contains(ua, "iphone") || strings.Contains(ua, "ipad") || strings.Contains(ua, "cpu os"):
		return "iOS"
	case strings.Contains(ua, "android"):
		return "Android"
	case strings.Contains(ua, "windows"):
		return "Windows"
	case strings.Contains(ua, "mac os x") || strings.Contains(ua, "macintosh"):
		return "macOS"
	case strings.Contains(ua, "linux") || strings.Contains(ua, "x11"):
		return "Linux"
	default:
		return ""
	}
}

// HashRefreshToken hashes a raw refresh token string with SHA-256 for storage.
func HashRefreshToken(rawToken string) string {
	sum := sha256.Sum256([]byte(rawToken))
	return hex.EncodeToString(sum[:])
}

