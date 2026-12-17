package middleware

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

type ClientKindMiddleware gin.HandlerFunc
type ClientSource string

const (
	ClientSourceBrowser    ClientSource = "browser"
	ClientSourceNonBrowser ClientSource = "non_browser"
	ClientSourceKey        string       = "client_source"
)

func looksLikeBrowserUA(ua string) bool {
	if !strings.HasPrefix(ua, "Mozilla/5.0") {
		return false
	}

	lower := strings.ToLower(ua)

	botMarkers := []string{
		"bot", "spider", "crawler", "headlesschrome", "lighthouse", "google-inspectiontool",
	}

	for _, marker := range botMarkers {
		if strings.Contains(lower, marker) {
			return false
		}
	}

	if strings.Contains(lower, "; wv)") || strings.Contains(lower, "; wv;") {
		return false
	}

	return strings.Contains(lower, "chrome/") || strings.Contains(lower, "crios/") || strings.Contains(lower, "firefox/") || strings.Contains(lower, "fxios/") || strings.Contains(lower, "edg/") || strings.Contains(lower, "edgios/") || strings.Contains(lower, "opr/") || strings.Contains(lower, "safari/")
}

func classifyClientSource(r *http.Request) ClientSource {
	if explicit := strings.ToLower(strings.TrimSpace(r.Header.Get("X-Client-Type"))); explicit != "" {
		switch explicit {
		case "browser", "web":
			return ClientSourceBrowser
		case "app", "non-browser", "non_browser", "native", "mobile", "deskto", "cli", "service":
			return ClientSourceNonBrowser
		}
	}

	secFetchMode := r.Header.Get("Sec-Fetch-Mode")
	secFetchSite := r.Header.Get("Sec-Fetch-Site")
	origin := r.Header.Get("Origin")
	hasBrowserFetchSignal := secFetchMode != "" || secFetchSite != "" || origin != ""
	ua := strings.TrimSpace(r.Header.Get("User-Agent"))
	if !looksLikeBrowserUA(ua) || !hasBrowserFetchSignal {
		return ClientSourceNonBrowser
	}

	return ClientSourceBrowser
}

func IdentifyClientType() ClientKindMiddleware {
	return func(c *gin.Context) {
		src := classifyClientSource(c.Request)
		c.Set(ClientSourceKey, src)
		c.Next()
	}
}

func GetClientSource(c *gin.Context) ClientSource {
	if val, exists := c.Get(ClientSourceKey); exists {
		if source, ok := val.(ClientSource); ok {
			return source
		}
	}
	return ClientSourceNonBrowser
}
