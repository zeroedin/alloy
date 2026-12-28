package fetch

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/zeroedin/alloy/internal/ordered"
)

// FetchResult holds fetched data along with cache metadata.
type FetchResult struct {
	Data     interface{}
	CachedAt time.Time
	Source   string
}

// requestTimeout is how long a rest or graphql request can take.
const requestTimeout = 30 * time.Second

// send makes a source's request, with its headers (issue #1559).
func send(req *http.Request, headers []Header) (*http.Response, error) {
	setHeaders(req, headers)
	client := &http.Client{Timeout: requestTimeout, CheckRedirect: checkRedirect(headers)}
	return client.Do(req)
}

// FetchREST fetches data from a REST endpoint and parses the JSON response.
func FetchREST(url string, headers ...Header) (interface{}, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("fetch request failed for %s: %w", url, err)
	}
	resp, err := send(req, headers)
	if err != nil {
		return nil, fmt.Errorf("fetch request failed for %s: %w", url, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("fetch HTTP %d from %s%s", resp.StatusCode, url, refused(resp.StatusCode, headers))
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("fetch read error for %s: %w", url, err)
	}

	var result interface{}
	if err := jsonCodec.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("fetch JSON parse error for %s: %w", url, &replyError{body, err})
	}

	return result, nil
}

// FetchGraphQL sends a GraphQL query and returns the unwrapped data.
func FetchGraphQL(endpoint, query string, headers ...Header) (interface{}, error) {
	reqBody, err := jsonCodec.Marshal(map[string]string{"query": query})
	if err != nil {
		return nil, fmt.Errorf("graphql request encoding error: %w", err)
	}

	req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(reqBody))
	if err != nil {
		return nil, fmt.Errorf("graphql request failed for %s: %w", endpoint, err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := send(req, headers)
	if err != nil {
		return nil, fmt.Errorf("graphql request failed for %s: %w", endpoint, err)
	}
	defer resp.Body.Close()

	body, readErr := io.ReadAll(resp.Body)

	if resp.StatusCode >= 400 {
		// A server can say why in an errors array, as for a query it
		// can't parse. A body that isn't GraphQL leaves only the status.
		var raw map[string]interface{}
		if readErr == nil && jsonCodec.Unmarshal(body, &raw) == nil {
			if err := graphQLErrors(raw); err != nil {
				return nil, fmt.Errorf("graphql HTTP %d from %s%s: %w", resp.StatusCode, endpoint, refused(resp.StatusCode, headers), err)
			}
		}
		return nil, fmt.Errorf("graphql HTTP %d from %s%s", resp.StatusCode, endpoint, refused(resp.StatusCode, headers))
	}

	if readErr != nil {
		return nil, fmt.Errorf("graphql read error for %s: %w", endpoint, readErr)
	}

	var raw map[string]interface{}
	if err := jsonCodec.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("graphql JSON parse error for %s: %w", endpoint, &replyError{body, err})
	}

	return UnwrapGraphQLData(raw)
}

// cacheEntry holds cached data with a timestamp.
type cacheEntry struct {
	Data     interface{} `json:"data"`
	CachedAt time.Time   `json:"cached_at"`
}

// GetCached returns cached data if the TTL has not expired.
func GetCached(name, cacheDir string, ttl int) (interface{}, bool) {
	data, found, _ := GetCachedWithTTL(name, cacheDir, ttl)
	return data, found
}

// SaveCache writes fetched data to the cache directory.
func SaveCache(name, cacheDir string, data interface{}) error {
	if err := os.MkdirAll(cacheDir, 0755); err != nil {
		return fmt.Errorf("cache dir creation failed: %w", err)
	}

	entry := cacheEntry{
		Data:     data,
		CachedAt: time.Now(),
	}

	b, err := jsonCodec.Marshal(entry)
	if err != nil {
		return fmt.Errorf("cache serialization error: %w", err)
	}

	path := filepath.Join(cacheDir, name+".json")
	return os.WriteFile(path, b, 0644)
}

// ParseXML parses an XML response body into a map structure.
func ParseXML(data []byte) (map[string]interface{}, error) {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	result := make(map[string]interface{})

	var currentKey string
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("xml parse error: %w", err)
		}

		switch t := token.(type) {
		case xml.StartElement:
			if t.Name.Local != "root" {
				currentKey = t.Name.Local
			}
		case xml.CharData:
			if currentKey != "" {
				result[currentKey] = strings.TrimSpace(string(t))
			}
		case xml.EndElement:
			currentKey = ""
		}
	}

	return result, nil
}

// ParseCSVResponse parses a CSV response body into rows of maps.
// First row is treated as headers.
func ParseCSVResponse(data []byte) ([]map[string]string, error) {
	reader := csv.NewReader(bytes.NewReader(data))

	records, err := reader.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("csv parse error: %w", err)
	}

	if len(records) < 2 {
		return nil, nil
	}

	headers := records[0]
	var rows []map[string]string
	for _, record := range records[1:] {
		row := make(map[string]string, len(headers))
		for i, header := range headers {
			if i < len(record) {
				row[header] = record[i]
			}
		}
		rows = append(rows, row)
	}

	return rows, nil
}

// graphQLErrors returns an error with the messages in a GraphQL response's
// errors array, or nil when the array is missing or empty.
func graphQLErrors(raw map[string]interface{}) error {
	errs, _ := raw["errors"].([]interface{})
	if len(errs) == 0 {
		return nil
	}
	var messages []string
	for _, e := range errs {
		entry, _ := e.(map[string]interface{})
		if msg, _ := entry["message"].(string); msg != "" {
			messages = append(messages, msg)
		}
	}
	if len(messages) == 0 {
		return errors.New("graphql response has errors")
	}
	return fmt.Errorf("graphql response has errors: %s", strings.Join(messages, "; "))
}

// UnwrapGraphQLData extracts the "data" field from a GraphQL JSON response.
// A response with errors is an error even when it has data: a server sends
// null, or only part of the data, for the fields that failed (issue #1576).
func UnwrapGraphQLData(raw map[string]interface{}) (interface{}, error) {
	if err := graphQLErrors(raw); err != nil {
		return nil, err
	}
	data, ok := raw["data"]
	if !ok {
		return nil, fmt.Errorf("graphql response missing 'data' field")
	}
	return data, nil
}

// CacheDir returns the default cache directory path (.alloy/fetch-cache/).
func CacheDir(projectRoot string) string {
	return filepath.Join(projectRoot, ".alloy", "fetch-cache") + "/"
}

// GetCachedWithTTL returns cached data only if it hasn't expired.
func GetCachedWithTTL(name, cacheDir string, ttlSeconds int) (interface{}, bool, error) {
	raw, found := readCacheData(name, cacheDir, ttlSeconds)
	if !found {
		return nil, false, nil
	}
	if len(raw) == 0 {
		return nil, true, nil
	}

	var data interface{}
	if err := jsonCodec.Unmarshal(raw, &data); err != nil {
		return nil, false, nil
	}
	return data, true, nil
}

// GetCachedPluginSource returns a plugin source's cached result, as a fresh
// call gives it: objects are *ordered.Map in the order the source returned
// their keys, with the result's own size and first keys winning
// (issue #1392). It shares the cache file format and TTL rules with
// GetCached, which REST sources keep using.
func GetCachedPluginSource(name, cacheDir string, ttlSeconds int) (interface{}, bool) {
	raw, found := readCacheData(name, cacheDir, ttlSeconds)
	if !found {
		return nil, false
	}
	if len(raw) == 0 {
		return nil, true
	}

	data, err := ordered.UnmarshalJSONValue(raw)
	if err != nil {
		return nil, false
	}
	return ordered.OwnKeysFirst(data), true
}

// readCacheData returns the raw JSON of a cache entry's data if the entry
// exists, parses and hasn't expired. The data is empty when the entry has no
// data key.
func readCacheData(name, cacheDir string, ttlSeconds int) (json.RawMessage, bool) {
	// TTL of 0 means already expired
	if ttlSeconds == 0 {
		return nil, false
	}

	path := filepath.Join(cacheDir, name+".json")
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}

	var entry struct {
		Data     json.RawMessage `json:"data"`
		CachedAt time.Time       `json:"cached_at"`
	}
	if err := jsonCodec.Unmarshal(b, &entry); err != nil {
		return nil, false
	}

	if ttlSeconds > 0 && time.Since(entry.CachedAt) > time.Duration(ttlSeconds)*time.Second {
		return nil, false
	}

	return entry.Data, true
}

// PluginSourceHandler is a function provided by a plugin to fetch data.
type PluginSourceHandler func(config map[string]interface{}) (interface{}, error)

// pluginSources holds registered plugin source handlers.
var (
	pluginSources  = make(map[string]PluginSourceHandler)
	pluginSourceMu sync.RWMutex
)

// RegisterPluginSource registers a named plugin source handler.
func RegisterPluginSource(name string, handler PluginSourceHandler) {
	pluginSourceMu.Lock()
	defer pluginSourceMu.Unlock()
	pluginSources[name] = handler
}

// FetchPluginSource invokes the registered plugin source handler by name.
func FetchPluginSource(name string, config map[string]interface{}) (interface{}, error) {
	pluginSourceMu.RLock()
	handler, ok := pluginSources[name]
	pluginSourceMu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("plugin source %q not registered", name)
	}
	return handler(config)
}

// RegisteredPluginSources returns the names of all registered plugin source handlers.
func RegisteredPluginSources() []string {
	pluginSourceMu.RLock()
	defer pluginSourceMu.RUnlock()
	names := make([]string, 0, len(pluginSources))
	for name := range pluginSources {
		names = append(names, name)
	}
	return names
}

// ResetPluginSources clears all registered plugin source handlers.
// Intended for test isolation.
func ResetPluginSources() {
	pluginSourceMu.Lock()
	defer pluginSourceMu.Unlock()
	pluginSources = make(map[string]PluginSourceHandler)
}
