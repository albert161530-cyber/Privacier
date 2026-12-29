package main

import (
	"context"
	"encoding/json"
	"html"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

var translationLock sync.Mutex
var translationCancel context.CancelFunc

// Called by the settings owner. Changing languages or opting out cancels
// outstanding requests instead of queuing many full catalogs.
func scheduleTranslation(code string, enabled bool) {
	if translationCancel != nil {
		translationCancel()
		translationCancel = nil
	}
	if !enabled || code == "en" || !language.MatchString(code) { return }
	ctx, cancel := context.WithCancel(context.Background())
	translationCancel = cancel
	go completeTranslation(ctx,code)
}

func usableTranslation(s string) bool {
	s = strings.TrimSpace(s)
	return s!="" && len(s)<=2000 && !strings.ContainsRune(s,'\x00') &&
		!strings.HasPrefix(strings.ToUpper(s),"MYMEMORY WARNING")
}

func translationPriority(k string) int {
	switch {
	case strings.HasPrefix(k,"route_"), strings.HasPrefix(k,"dns_"), strings.HasPrefix(k,"guard_"),
		strings.HasPrefix(k,"onion_"), strings.HasPrefix(k,"xray_"), strings.HasPrefix(k,"hid_"),
		strings.HasPrefix(k,"browser_"), strings.HasPrefix(k,"curl_"):
		return 0
	case strings.HasPrefix(k,"site_note_"), strings.HasPrefix(k,"site_kind_"):
		return 2
	default:
		return 1
	}
}

// Translate only bundled UI resources. Diagnostics, bridge strings, settings,
// browsing data and Tor state are never sent to the translation service.
func completeTranslation(ctx context.Context, languageCode string) {
	translationLock.Lock()
	defer translationLock.Unlock()
	if ctx.Err()!=nil || !language.MatchString(languageCode) || languageCode == "en" {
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
		if source != "" && local[key] == "" && !usableTranslation(cache[key]) && len(source) <= 450 {
			keys = append(keys, key)
		}
	}
	sort.Slice(keys,func(i,j int) bool {
		a,b:=translationPriority(keys[i]),translationPriority(keys[j])
		if a!=b {return a<b}
		return keys[i]<keys[j]
	})
	if len(keys) == 0 {
		return
	}

	client := &http.Client{Timeout: 12 * time.Second}
	consecutiveFailures := 0
	changed := false
	persisted := false
	saveCache := func() {
		if atomic(name,cache)==nil {
			changed=false
			persisted=true
		}
	}
	seen := make(map[string]string)
	for index, key := range keys {
		if ctx.Err()!=nil {break}
		if value,ok:=seen[base[key]];ok {
			cache[key]=value
			changed=true
			continue
		}
		query := url.Values{"q": {base[key]}, "langpair": {"en|" + languageCode}}
		address := "https://api.mymemory.translated.net/get?" + query.Encode()
		req, err := http.NewRequestWithContext(ctx,http.MethodGet, address, nil)
		if err != nil {
			break
		}
		req.Header.Set("User-Agent", "Privacier/"+version+" UI-Translation")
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
		value := strings.TrimSpace(html.UnescapeString(reply.ResponseData.TranslatedText))
		if !usableTranslation(value) {
			consecutiveFailures++
			time.Sleep(120 * time.Millisecond)
			if consecutiveFailures >= 3 {
				break
			}
			continue
		}
		consecutiveFailures = 0
		seen[base[key]]=value
		cache[key] = value
		changed = true
		// Persist in small batches so an interrupted translation run keeps its
		// completed work and does not have to repeat API requests.
		if index%5 == 4 || index == len(keys)-1 {
			saveCache()
		}
		time.Sleep(120 * time.Millisecond)
	}
	if changed {
		saveCache()
	}
	if persisted && ctx.Err()==nil {updateNotice("translations_ready", languageCode)}
}
