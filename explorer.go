package main

import (
	"context"
	"fmt"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// explorerBaseURL is the library web site. A variable so tests can point the
// explorer at a local test server.
var explorerBaseURL = "https://ollama.com"

var explorerClient = &http.Client{Timeout: 30 * time.Second}

// --- Data types ---

type explorerModel struct {
	Name   string
	Desc   string
	Pulls  string   // compact count, e.g. "26.1M" ("" if the page gave none)
	Params []string // parameter-size badges, e.g. ["8b", "70b"]
	Tags   int      // number of tags, 0 if unknown
}

type explorerTag struct {
	Tag     string // e.g. "8b-instruct-q4_K_M"
	SizeStr string // size as shown on the site, e.g. "4.9GB" (rounded there; the exact size comes later from the registry)
	Context string // e.g. "8K", "" if unknown
	Params  string // parameter size read from the tag name, e.g. "8b"
	Quant   string // quantization read from the tag name, e.g. "Q4_K_M"
}

type explorerDetail struct {
	Name string
	Desc string
	Tags []explorerTag
}

// The steps of the explorer screen.
type explorerPhase int

const (
	expLoadingList explorerPhase = iota
	expBrowse
	expLoadingDetail
	expTags
	expCheckingSize  // asking the registry for the exact download size
	expCheckingSpace // checking the free disk space
	expConfirm       // enough space: waiting for y/n
	expBlocked       // not enough space: download is refused
)

// --- Messages ---

type explorerListMsg struct {
	models []explorerModel
	err    error
}
type explorerDetailMsg struct {
	name   string
	detail explorerDetail
	err    error
}
type explorerSpaceMsg struct {
	free int64
	err  error
	ram  int64 // free RAM in bytes (0 = unknown)
	vram int64 // free memory of the biggest GPU (0 = unknown)
}

// --- Fetching (async commands) ---

func fetchExplorerList(query string) tea.Cmd {
	return func() tea.Msg {
		u := explorerBaseURL + "/library"
		if strings.TrimSpace(query) != "" {
			u = explorerBaseURL + "/search?q=" + url.QueryEscape(strings.TrimSpace(query))
		}
		body, err := fetchExplorerPage(u)
		if err != nil {
			return explorerListMsg{err: err}
		}
		models := parseLibraryPage(body)
		if len(models) == 0 {
			return explorerListMsg{err: fmt.Errorf("no models found on the library page (its layout may have changed)")}
		}
		return explorerListMsg{models: models}
	}
}

func fetchExplorerDetail(name string) tea.Cmd {
	return func() tea.Msg {
		u := explorerBaseURL + "/library/" + libraryPath(name) + "/tags"
		body, err := fetchExplorerPage(u)
		if err != nil {
			return explorerDetailMsg{name: name, err: err}
		}
		d := parseTagListPage(body, name)
		if len(d.Tags) == 0 {
			return explorerDetailMsg{name: name, err: fmt.Errorf("no tags found for %s (the library page layout may have changed)", name)}
		}
		return explorerDetailMsg{name: name, detail: d}
	}
}

func fetchExplorerPage(u string) (string, error) {
	req, err := http.NewRequest("GET", u, nil) //nolint:noctx // short GET, client timeout applies
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) ollama-tui")
	resp, err := explorerClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("could not reach ollama.com: %v (check your connection)", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return "", fmt.Errorf("not found on ollama.com")
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("ollama.com answered %s", resp.Status)
	}
	// Cap the read so a huge reply cannot fill up memory. The library page
	// is about 1 MB; 4 MB leaves room and still parses when cut short.
	b, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return "", fmt.Errorf("could not read ollama.com reply: %v", err)
	}
	return string(b), nil
}

// libraryPath escapes a model name for a URL, segment by segment, so a
// community name like "user/model" keeps its slash.
func libraryPath(name string) string {
	parts := strings.Split(name, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}

// --- Parsing the library pages ---

var (
	explorerHrefRe   = regexp.MustCompile(`href="/library/([^"?#]+)"`)
	explorerDescRe   = regexp.MustCompile(`(?s)<p[^>]*class="[^"]*(?:line-clamp-2|max-w-lg)[^"]*"[^>]*>(.*?)</p>`)
	explorerPullsRe  = regexp.MustCompile(`title="([0-9,]+) downloads"`)
	explorerBadgesRe = regexp.MustCompile(`([0-9]+(?:\.[0-9]+)?[mb])</span>`) // lowercase only: site badges are "8b"; this excludes pull counts like "121.8M"
	explorerTagsNRe  = regexp.MustCompile(`>\s*([0-9][0-9,]*) tags\s*<`)
	explorerMetaRe   = regexp.MustCompile(`<meta name="description" content="([^"]*)"`)
	explorerSizeRe   = regexp.MustCompile(`([0-9]+(?:\.[0-9]+)?)\s*(TB|GB|MB|KB)\b`)
	explorerCtxRe    = regexp.MustCompile(`([0-9]+(?:\.[0-9]+)?[KM])\b`)
	explorerParamRe  = regexp.MustCompile(`(?i)([0-9]+(?:\.[0-9]+)?(?:b|m))`)
	explorerQuantRe  = regexp.MustCompile(`(?i)(q[0-9][0-9]*(?:_[a-z0-9]+)*|fp16|f16)`)
	plainTagRe       = regexp.MustCompile(`(?s)<[^>]*>`)
)

// cleanHTMLText strips tags and squeezes whitespace, for page fragments.
func cleanHTMLText(s string) string {
	s = plainTagRe.ReplaceAllString(s, " ")
	return strings.Join(strings.Fields(html.UnescapeString(s)), " ")
}

// parseLibraryPage reads the model cards of /library or of a /search result.
func parseLibraryPage(body string) []explorerModel {
	locs := explorerHrefRe.FindAllStringSubmatchIndex(body, -1)
	var out []explorerModel
	seen := map[string]bool{}
	for i, loc := range locs {
		name := html.UnescapeString(body[loc[2]:loc[3]])
		if name == "" || strings.Contains(name, ":") || strings.HasSuffix(name, "/tags") {
			continue // a tag link or the "view all tags" link, not a model
		}
		if !validModelPart(name, true) || seen[name] {
			continue
		}
		seen[name] = true
		end := len(body)
		if i+1 < len(locs) {
			end = locs[i+1][0]
		}
		if end > loc[0]+8000 {
			end = loc[0] + 8000
		}
		seg := body[loc[0]:end]

		m := explorerModel{Name: name}
		if dm := explorerDescRe.FindStringSubmatch(seg); dm != nil {
			m.Desc = cleanHTMLText(dm[1])
		}
		if pm := explorerPullsRe.FindStringSubmatch(seg); pm != nil {
			if n, err := strconv.ParseInt(strings.ReplaceAll(pm[1], ",", ""), 10, 64); err == nil {
				m.Pulls = compactCount(n)
			}
		}
		for _, b := range explorerBadgesRe.FindAllStringSubmatch(seg, -1) {
			if !containsString(m.Params, b[1]) {
				m.Params = append(m.Params, b[1])
			}
		}
		if tm := explorerTagsNRe.FindStringSubmatch(seg); tm != nil {
			m.Tags, _ = strconv.Atoi(strings.ReplaceAll(tm[1], ",", ""))
		}
		out = append(out, m)
	}
	return out
}

// parseTagListPage reads the tag table of /library/<model>/tags. The site
// shows each tag twice (a mobile card and a desktop row); the first
// occurrence wins and later duplicates are skipped.
func parseTagListPage(body, name string) explorerDetail {
	d := explorerDetail{Name: name}
	if mm := explorerMetaRe.FindStringSubmatch(body); mm != nil {
		d.Desc = cleanHTMLText(mm[1])
	}
	linkRe := regexp.MustCompile(`href="/library/` + regexp.QuoteMeta(name) + `:([^"]+)"`)
	seen := map[string]bool{}
	for _, loc := range linkRe.FindAllStringSubmatchIndex(body, -1) {
		tag := html.UnescapeString(body[loc[2]:loc[3]])
		if tag == "" || seen[tag] {
			continue
		}
		seen[tag] = true
		winEnd := loc[1] + 3000
		if winEnd > len(body) {
			winEnd = len(body)
		}
		win := body[loc[1]:winEnd]
		t := explorerTag{Tag: tag}
		if sm := explorerSizeRe.FindStringSubmatch(win); sm != nil {
			t.SizeStr = sm[1] + sm[2]
			// The context size is the first "8K"-style value after the size.
			rest := win[strings.Index(win, sm[0])+len(sm[0]):]
			if cm := explorerCtxRe.FindStringSubmatch(rest); cm != nil {
				t.Context = cm[1]
			}
		}
		if pm := explorerParamRe.FindStringSubmatch(tag); pm != nil {
			t.Params = pm[1]
		}
		if qm := explorerQuantRe.FindStringSubmatch(tag); qm != nil {
			t.Quant = strings.ToUpper(qm[1])
		}
		d.Tags = append(d.Tags, t)
	}
	return d
}

// compactCount formats a download count the way the site does: 89.4M, 950K.
func compactCount(n int64) string {
	switch {
	case n >= 1_000_000_000:
		return strconv.FormatFloat(float64(n)/1e9, 'f', 1, 64) + "B"
	case n >= 1_000_000:
		return strconv.FormatFloat(float64(n)/1e6, 'f', 1, 64) + "M"
	case n >= 1_000:
		return strconv.FormatFloat(float64(n)/1e3, 'f', 1, 64) + "K"
	}
	return strconv.FormatInt(n, 10)
}

// --- Disk space ---

// modelsDir is the folder Ollama stores models in on this machine:
// $OLLAMA_MODELS if set, else ~/.ollama/models.
func modelsDir() string {
	if v := strings.TrimSpace(os.Getenv("OLLAMA_MODELS")); v != "" {
		return v
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		home = os.Getenv("HOME")
	}
	return filepath.Join(home, ".ollama", "models")
}

// freeSpaceFn is freeDiskSpace; a variable so tests can fake the disk.
var freeSpaceFn = freeDiskSpace

// checkDiskSpaceCmd asks the operating system how much room is free on the
// disk that holds the models folder, without blocking the UI.
// It also reads the free memory, so the download can warn when the model looks
// too big to load. Both readings happen off the UI goroutine.
func checkDiskSpaceCmd() tea.Cmd {
	return func() tea.Msg {
		free, err := freeSpaceFn(existingDir(modelsDir()))
		ram, vram := memoryFree()
		return explorerSpaceMsg{free: free, err: err, ram: ram, vram: vram}
	}
}

// existingDir walks up until it finds a folder that exists (the models
// folder may not exist yet on a fresh install).
func existingDir(p string) string {
	for {
		if _, err := os.Stat(p); err == nil {
			return p
		}
		parent := filepath.Dir(p)
		if parent == p {
			return p
		}
		p = parent
	}
}

// enoughSpace reports whether free bytes cover size plus a 10% buffer, and
// returns the needed bytes (size + 10%). A size of 0 (unknown) always fits.
func enoughSpace(size, free int64) (bool, int64) {
	need := size + size/10
	return free >= need, need
}

// isLocalHost reports whether the Ollama host runs on this machine. Only
// then does the local free-space check say anything about the download.
func (m model) isLocalHost() bool {
	if m.host == "" {
		return true
	}
	u, err := url.Parse(m.host)
	if err != nil {
		return false
	}
	h := u.Hostname()
	return h == "localhost" || h == "::1" || strings.HasPrefix(h, "127.")
}

// --- Screen wiring ---

func newExplorerInput() textinput.Model {
	in := textinput.New()
	in.Prompt = "┃ "
	in.Placeholder = "name, e.g. llama3 (Enter to search)"
	in.CharLimit = 64
	return in
}

func (m *model) openExplorer() {
	for i := range m.pullInputs {
		m.pullInputs[i].Blur()
	}
	m.expInput.Blur()
	m.expTyping = false
	m.expDesc = false
	m.expQuery = ""
	m.expInput.SetValue("")
	m.expModels = nil
	m.expCursor = 0
	m.expErr = ""
	m.expDetailName = ""
	m.expDetail = nil
	m.expTagCursor = 0
	m.expSelRef = ""
	m.expPhase = expLoadingList
	m.state = stateExplorer
}

// startExplorerPull hands the download over to the existing pull screen and
// its progress logic. The name fields are prefilled, so an error there
// shows the model that was picked here.
func (m *model) startExplorerPull() tea.Cmd {
	name, tag := m.expSelRef, "latest"
	if i := strings.LastIndex(m.expSelRef, ":"); i >= 0 {
		name, tag = m.expSelRef[:i], m.expSelRef[i+1:]
	}
	m.pullInputs[0].SetValue(name)
	m.pullInputs[1].SetValue(tag)
	for i := range m.pullInputs {
		m.pullInputs[i].Blur()
	}
	m.expInput.Blur()
	m.pullModel = m.expSelRef
	m.pullSize = m.expSize
	m.pullErr = ""
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan pullEvent)
	m.pullCancel = cancel
	m.pullChan = ch
	m.state = stateModelPull
	m.pullStep = pullDownloading
	m.pullDone = 0
	m.pullTotal = m.expSize
	m.pullStatus = "starting"
	m.pullSuccess = false
	m.pullStart = time.Now()
	return tea.Batch(startPull(ctx, m.host, m.pullModel, m.pullSize, ch), waitForPull(ch))
}
