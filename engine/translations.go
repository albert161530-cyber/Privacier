package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

var translationLock sync.Mutex

// Translate only bundled UI resources. Diagnostics, bridge strings, settings,
// browsing data and Tor state are never sent to the translation service.
func completeTranslation(languageCode string) {
	translationLock.Lock()
	defer translationLock.Unlock()
	if !language.MatchString(languageCode) || languageCode == "en" {
		return
	}
	var base, local map[string]string
	if read(asset("locales", "en.json"), &base) != nil {
		return
	}
	local = map[string]string{}
	localeCode := languageCode
	if languageCode == "zh-CN" {
		localeCode = "zh"
	}
	_ = read(asset("locales", localeCode+".json"), &local)
	name := path("translation-" + languageCode + ".json")
	cache := map[string]string{}
	_ = read(name, &cache)
	if cache == nil {
		cache = map[string]string{}
	}

	keys := make([]string, 0, len(base))
	for key, source := range base {
		// Preserve human-reviewed translations and cached results. MyMemory's
		// free endpoint has a per-request size cap, so long paragraphs stay in
		// English fallback rather than being truncated or corrupted.
		if source != "" && local[key] == "" && cache[key] == "" && len(source) <= 450 {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	if len(keys) == 0 {
		return
	}

	client := &http.Client{Timeout: 12 * time.Second}
	consecutiveFailures := 0
	changed := false
	for index, key := range keys {
		query := url.Values{"q": {base[key]}, "langpair": {"en|" + languageCode}}
		address := "https://api.mymemory.translated.net/get?" + query.Encode()
		req, err := http.NewRequest(http.MethodGet, address, nil)
		if err != nil {
			break
		}
		req.Header.Set("User-Agent", "Privacier/3.4 UI-Translation")
		res, err := client.Do(req)
		if err != nil {
			consecutiveFailures++
			time.Sleep(120 * time.Millisecond)
			if consecutiveFailures >= 3 {
				break
			}
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(res.Body, 256*1024))
		status := res.StatusCode
		_ = res.Body.Close()
		if readErr != nil || status != http.StatusOK || len(body) >= 256*1024 {
			consecutiveFailures++
			time.Sleep(120 * time.Millisecond)
			if consecutiveFailures >= 3 {
				break
			}
			continue
		}
		var reply struct {
			ResponseStatus int
			ResponseData   struct{ TranslatedText string }
		}
		if json.Unmarshal(body, &reply) != nil || reply.ResponseStatus != 200 {
			consecutiveFailures++
			time.Sleep(120 * time.Millisecond)
			if consecutiveFailures >= 3 {
				break
			}
			continue
		}
		value := strings.TrimSpace(reply.ResponseData.TranslatedText)
		if value == "" || len(value) > 2000 || strings.ContainsRune(value, '\x00') {
			consecutiveFailures++
			time.Sleep(120 * time.Millisecond)
			if consecutiveFailures >= 3 {
				break
			}
			continue
		}
		consecutiveFailures = 0
		cache[key] = value
		changed = true
		// Persist in small batches so an interrupted translation run keeps its
		// completed work and does not have to repeat API requests.
		if index%5 == 4 || index == len(keys)-1 {
			_ = atomic(name, cache)
			changed = false
		}
		time.Sleep(120 * time.Millisecond)
	}
	if changed {
		_ = atomic(name, cache)
	}
	updateNotice("translations_ready", languageCode)
}
