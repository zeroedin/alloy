// Package links reads the links in a finished page and works out which ones
// point within the site, and where to (issue #1561).
package links

import (
	"bytes"
	"net/url"
	"path"
	"strings"
	"unique"

	"golang.org/x/net/html"
)

// Link is a link to somewhere within the site.
type Link struct {
	Written string // as the page has it: "../team/#staff"
	Target  string // the address within the site, decoded: "/team/"
	Base    string // the page's <base>, when Target starts from it
}

// Page is a page of the site with its links. The same link on many pages, as
// in a menu, is kept once.
type Page struct {
	URL    string
	Source string // the file to edit to change it
	Links  []unique.Handle[Link]
	Alias  bool // URL is an alias, and Links only those that lead elsewhere from it
}

// Site is where the site is served, from its baseURL.
type Site struct {
	scheme, host string // empty without a full baseURL
	path         string // with a slash at both ends: "/", "/docs/"
}

// NewSite returns the Site at baseURL.
func NewSite(baseURL string) Site {
	s := Site{path: "/"}
	if u, err := url.Parse(strings.TrimSpace(baseURL)); err == nil {
		if u.Scheme != "" && u.Host != "" {
			s.scheme, s.host = u.Scheme, hostOf(u.Scheme, u.Host)
		}
		if p := strings.Trim(u.Path, "/"); p != "" {
			s.path = "/" + p + "/"
		}
	}
	return s
}

// checked lists the attributes with links in them, by element.
var checked = map[string][]string{
	"a":      {"href"},
	"img":    {"src", "srcset"},
	"source": {"src", "srcset"},
	"link":   {"href"},
	"script": {"src"},
}

// In returns the links within the site in an HTML page, each once, in the
// page's order. outputPath is the page's file in the output, such as
// "about/index.html": relative links start from its folder.
func (s Site) In(page []byte, outputPath string) []unique.Handle[Link] {
	// Where relative links start from: a folder on the site's host. A <base>
	// can change it, to another site too.
	folder, onHost := s.path+strings.TrimPrefix(outputPath, "/"), true
	folder = folder[:strings.LastIndex(folder, "/")+1]
	hasBase, base := false, ""

	var found []unique.Handle[Link]
	seen := make(map[string]bool)
	add := func(written string) {
		written = strings.TrimSpace(written)
		if seen[written] {
			return
		}
		seen[written] = true
		address, ok := s.resolve(written, folder, onHost)
		if !ok {
			return
		}
		// The site is only what's under baseURL's path.
		if !strings.HasPrefix(address+"/", s.path) {
			return
		}
		target := strings.TrimPrefix(address, strings.TrimSuffix(s.path, "/"))
		if target == "" {
			target = "/"
		}
		link := Link{Written: written, Target: target}
		if _, _, full := CutScheme(written); !full && !strings.HasPrefix(written, "/") {
			link.Base = base
		}
		found = append(found, unique.Make(link))
	}

	z := html.NewTokenizer(bytes.NewReader(page))
	for {
		switch z.Next() {
		case html.ErrorToken: // the end of the page
			return found
		case html.StartTagToken, html.SelfClosingTagToken:
			tag, hasAttr := z.TagName()
			name := string(tag)
			if name == "noscript" {
				// Its content is markup when scripts are off.
				z.NextIsNotRawText()
			}
			attrs := checked[name]
			isBase := name == "base" && !hasBase
			if attrs == nil && !isBase {
				continue
			}
			for hasAttr {
				var key, value []byte
				key, value, hasAttr = z.TagAttr()
				switch attr := string(key); {
				case isBase && attr == "href":
					hasBase = true
					address, _, _ := strings.Cut(string(value), "#")
					if strings.TrimSpace(address) == "" {
						continue // the page itself
					}
					base = string(value)
					if folder, onHost = s.resolve(address, folder, onHost); onHost {
						folder = folder[:strings.LastIndex(folder, "/")+1]
					}
				case len(attrs) > 0 && attr == attrs[0]:
					add(string(value))
				case len(attrs) > 1 && attr == attrs[1]:
					for _, u := range srcset(string(value)) {
						add(u)
					}
				}
			}
		}
	}
}

// lineBreaks removes what browsers drop inside an address.
var lineBreaks = strings.NewReplacer("\t", "", "\n", "", "\r", "")

// resolve returns the path on the site's host that link points to, as a
// browser finds it, decoded and without its query and fragment. It returns
// false for a link to another site, one that isn't an address, such as
// mailto:, and one to a place on the page itself.
func (s Site) resolve(link, folder string, onHost bool) (string, bool) {
	link = lineBreaks.Replace(strings.TrimSpace(link))
	if i := strings.IndexAny(link, "?#"); i >= 0 {
		link = link[:i]
	}
	if link == "" {
		return "", false
	}
	if scheme, rest, ok := CutScheme(link); ok {
		host, found := strings.CutPrefix(rest, "//")
		if !found || s.host == "" || scheme != s.scheme {
			return "", false
		}
		link = "/"
		if i := strings.Index(host, "/"); i >= 0 {
			host, link = host[:i], host[i:]
		}
		if hostOf(scheme, host) != s.host {
			return "", false
		}
	} else {
		if !onHost || strings.HasPrefix(link, "//") {
			return "", false
		}
		if !strings.HasPrefix(link, "/") {
			link = escapePercent(folder) + link
		}
	}

	link = decode(link)
	address := path.Clean(link)
	last := link[strings.LastIndex(link, "/")+1:]
	if address != "/" && (last == "" || last == "." || last == "..") {
		address += "/"
	}
	return address, true
}

// CutScheme splits "https://example.com" into "https" and "//example.com". A
// colon later in a path, as in "/a:b", doesn't make a scheme.
func CutScheme(link string) (scheme, rest string, ok bool) {
	scheme, rest, ok = strings.Cut(link, ":")
	if !ok || scheme == "" {
		return "", "", false
	}
	scheme = strings.ToLower(scheme)
	for i, c := range scheme {
		letter := c >= 'a' && c <= 'z'
		if !letter && (i == 0 || !strings.ContainsRune("0123456789+-.", c)) {
			return "", "", false
		}
	}
	return scheme, rest, true
}

// hostOf returns a host in lowercase, without the port its scheme implies.
func hostOf(scheme, host string) string {
	host = strings.ToLower(host)
	switch scheme {
	case "https":
		return strings.TrimSuffix(host, ":443")
	case "http":
		return strings.TrimSuffix(host, ":80")
	}
	return host
}

// decode decodes a path's %-encoding. A % that isn't part of one stays, as in
// a browser.
func decode(p string) string {
	if !strings.Contains(p, "%") {
		return p
	}
	var b strings.Builder
	for i := 0; i < len(p); i++ {
		if p[i] == '%' && i+2 < len(p) {
			if c, err := url.PathUnescape(p[i : i+3]); err == nil {
				b.WriteString(c)
				i += 2
				continue
			}
		}
		b.WriteByte(p[i])
	}
	return b.String()
}

// escapePercent keeps decode from changing p, a path that's decoded already.
func escapePercent(p string) string {
	return strings.ReplaceAll(p, "%", "%25")
}

// srcset returns the addresses in a srcset attribute: "a.png 1x, b.png 2x".
// Only a comma after a space, or one that ends an address, separates them, so
// an address can have a comma in it.
func srcset(value string) []string {
	const space = " \t\n\f\r"
	var urls []string
	for {
		value = strings.TrimLeft(value, space+",")
		if value == "" {
			return urls
		}
		end := strings.IndexAny(value, space)
		if end < 0 {
			end = len(value)
		}
		address := value[:end]
		value = value[end:]
		trimmed := strings.TrimRight(address, ",")
		urls = append(urls, trimmed)
		if trimmed != address {
			continue
		}
		// Its descriptor, such as 2x, ends at the next comma.
		if i := strings.Index(value, ","); i >= 0 {
			value = value[i:]
		} else {
			value = ""
		}
	}
}
