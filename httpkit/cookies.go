package httpkit

import (
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
)

// cookieJarProvider supplies per-case cookie state.
type cookieJarProvider interface{ HTTPCookieJar() *CookieJar }

// CookieJar stores cookies within one case.
type CookieJar struct {
	// mu protects cookies across HTTP steps.
	mu sync.Mutex
	// cookies holds fixture-controlled values keyed by name.
	cookies map[string]*http.Cookie
}

// NewCookieJar creates empty per-case cookie state.
func NewCookieJar() *CookieJar { return new(CookieJar) }

// resolveCookieJar returns optional per-case cookie state from the harness.
func resolveCookieJar(harness any) *CookieJar {
	provider, ok := harness.(cookieJarProvider)
	if !ok {
		return nil
	}

	return provider.HTTPCookieJar()
}

// attach adds stored cookies to the next HTTP request in stable order.
func (jar *CookieJar) attach(request *http.Request) {
	jar.mu.Lock()
	defer jar.mu.Unlock()
	cookieNames := make([]string, 0, len(jar.cookies))
	for name := range jar.cookies {
		cookieNames = append(cookieNames, name)
	}
	sort.Strings(cookieNames)

	for _, name := range cookieNames {
		request.AddCookie(jar.cookies[name])
	}
}

// cookieValue returns a stored cookie value for fixture-controlled header derivation.
func (jar *CookieJar) cookieValue(name string) (string, bool) {
	jar.mu.Lock()
	defer jar.mu.Unlock()
	if jar.cookies == nil {
		return "", false
	}
	cookie, exists := jar.cookies[name]
	if !exists {
		return "", false
	}
	return cookie.Value, true
}

// store records Set-Cookie values for later explicit use by JSONC requests.
func (jar *CookieJar) store(cookies []*http.Cookie) {
	jar.mu.Lock()
	defer jar.mu.Unlock()
	if jar.cookies == nil {
		jar.cookies = make(map[string]*http.Cookie)
	}
	for _, cookie := range cookies {
		if cookie.MaxAge < 0 {
			delete(jar.cookies, cookie.Name)
			continue
		}
		cookieCopy := *cookie
		jar.cookies[cookie.Name] = &cookieCopy
	}
}

// applyRequestCookies keeps fixture cookie state separate from client-managed cookies.
func applyRequestCookies(harness any, client *http.Client, req *http.Request, spec *Request) (*CookieJar, error) {
	jar := resolveCookieJar(harness)
	if spec.UseCookies {
		if jar == nil {
			return nil, errors.New("use_cookies requires harness method HTTPCookieJar() *httpkit.CookieJar")
		}
		if client != nil && client.Jar != nil {
			return nil, errors.New("use_cookies conflicts with the HTTP client's Jar")
		}
		jar.attach(req)
	}
	if spec.CSRF != nil {
		if err := spec.CSRF.apply(req, jar); err != nil {
			return nil, err
		}
	}
	return jar, nil
}

// CSRFConfig copies one stored cookie value into a request header.
type CSRFConfig struct {
	// Cookie names the stored token.
	Cookie string `json:"cookie"`
	// Header receives the token.
	Header string `json:"header"`
}

// validate checks required fields and conflicts visible from the fixture alone.
func (c CSRFConfig) validate(headers map[string]bool) error {
	header := strings.TrimSpace(c.Header)
	if strings.TrimSpace(c.Cookie) == "" || header == "" {
		return errors.New("csrf.cookie and csrf.header are required")
	}
	return validateCSRFHeader(header, headers[http.CanonicalHeaderKey(header)])
}

// validateCSRFHeader prevents CSRF injection from replacing existing or reserved headers.
func validateCSRFHeader(header string, exists bool) error {
	if exists || strings.EqualFold(header, "Host") {
		return fmt.Errorf("csrf header %q conflicts with an existing or reserved header", header)
	}
	return nil
}

// apply derives the header from the jar without overwriting assembled headers.
func (c CSRFConfig) apply(req *http.Request, jar *CookieJar) error {
	cookie, header := strings.TrimSpace(c.Cookie), strings.TrimSpace(c.Header)
	_, exists := req.Header[http.CanonicalHeaderKey(header)]
	if err := validateCSRFHeader(header, exists); err != nil {
		return err
	}
	if jar == nil {
		return errors.New("csrf requires harness method HTTPCookieJar() *httpkit.CookieJar")
	}
	token, ok := jar.cookieValue(cookie)
	if !ok {
		return fmt.Errorf("csrf cookie %q is not available in HTTPCookieJar", cookie)
	}
	req.Header.Set(header, token)
	return nil
}
