package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// updateKeyA handles the key prelude (Error screen, Ctrl+C, console,
// exit question) and the host input, file attach, attachment list,
// settings, history, API keys, explorer and model pull screens. It
// reports handled=false when the key belongs to the model-select or
// chat screen, which updateKeyB (input_chat.go) then handles.
// Split out of Update so the files stay reviewable.
func (m model) updateKeyA(msg tea.KeyMsg, cmds []tea.Cmd) (tea.Model, tea.Cmd, bool) {
	if m.state == stateError {
		if msg.String() == "ctrl+c" {
			if m.ollamaCmd != nil {
				m.exitState = stateError
				m.state = stateExiting
				return m, nil, true
			}
			return m, tea.Quit, true
		}
		if msg.String() == "r" || msg.String() == "R" {
			// Try again: this starts Ollama when it is installed, and loads
			// the model list when the install is already fine.
			m.state = stateSelectModel
			m.listError = ""
			m.errText = ""
			m.statusMsg = "Trying again..."
			m.statusIsError = false
			return m, (&m).reloadModels(), true
		}
		if msg.String() == "enter" || msg.String() == "esc" {
			if !m.keepServer {
				stopOllama(m.ollamaCmd)
			}
			return m, tea.Quit, true
		}
		return m, nil, true
	}

	if msg.String() == "ctrl+c" {
		m.console = false // so the exit question below is visible
		if m.pullCancel != nil {
			m.pullCancel()
		}
		// Ask about stopping the server whenever this app started one,
		// on every screen and in the console. With no server of our own
		// there is nothing to ask, so quit at once.
		if m.ollamaCmd != nil {
			m.exitState = m.state
			m.state = stateExiting
			m.textarea.Blur()
			m.promptInput.Blur()
			m.fileInput.Blur()
			m.hostInput.Blur()
			m.expInput.Blur()
		} else {
			return m, tea.Quit, true
		}
	}

	// One message, full screen, in plain text: the terminal's own selection
	// copies just the part the user wants.
	if m.state == stateSelectText {
		switch msg.String() {
		case "esc", "enter":
			m.state = stateChat
			return m, nil, true
		case "up", "k":
			m.selectVP.LineUp(1)
		case "down", "j":
			m.selectVP.LineDown(1)
		case "pgup":
			m.selectVP.PageUp()
		case "pgdown":
			m.selectVP.PageDown()
		case "home", "g":
			m.selectVP.GotoTop()
		case "end", "G":
			m.selectVP.GotoBottom()
		}
		return m, nil, true
	}

	// Ctrl+G opens the console from anywhere.
	if msg.String() == "ctrl+g" && !m.console && m.state != stateExiting {
		m.openConsole()
		return m, nil, true
	}
	// Alt+H shows or hides the CPU / RAM / GPU percentages in the header.
	if msg.String() == "alt+h" && m.state == stateChat && !m.console {
		statsCmd := m.toggleStats()
		return m, statsCmd, true
	}
	if m.console {
		consoleCmd := m.updateConsoleKey(msg)
		return m, consoleCmd, true
	}
	if m.state == stateExiting {
		if msg.String() == "y" || msg.String() == "Y" {
			stopOllama(m.ollamaCmd)
			return m, tea.Quit, true
		}
		if msg.String() == "n" || msg.String() == "N" || msg.String() == "esc" {
			m.state = m.exitState // not quitting: go back where we were
			if m.exitState == stateChat {
				m.textarea.Focus()
			}
			if m.expTyping {
				m.expInput.Focus()
			}
			return m, nil, true
		}
		return m, nil, true
	}

	if m.state == stateResume {
		s := m.resume
		switch msg.String() {
		case "y", "Y":
			m.resume = nil
			if s != nil {
				m.messages = s.Messages
			}
			m.state = stateChat
			m.focusMode = "textarea"
			m.selectedMsg = -1
			m.autoScroll = true
			m.textarea.Focus()
			m.updateViewport()
			m.viewport.GotoBottom()
			m.statusMsg = "Continued the last chat."
			m.statusIsError = false
			return m, clearStatusCmd(5 * time.Second), true
		case "n", "N", "esc":
			m.resume = nil
			m.state = stateChat
			m.focusMode = "textarea"
			m.textarea.Focus()
			return m, nil, true
		}
		return m, nil, true
	}

	if m.state == stateHostInput {
		switch msg.String() {
		case "esc":
			m.state = stateSelectModel
			m.hostInput.Blur()
			return m, nil, true
		case "enter":
			if newHost := normalizeHost(m.hostInput.Value()); newHost != "" {
				m.host = newHost
			}
			m.state = stateLoading
			m.hostInput.Blur()
			return m, fetchModels(m.host), true
		}
		var cmd tea.Cmd
		m.hostInput, cmd = m.hostInput.Update(msg)
		return m, cmd, true
	}

	if m.state == stateFileAttach {
		switch msg.String() {
		case "esc":
			m.state = stateChat
			m.focusMode = "textarea"
			m.swapIndex = -1
			m.fileInput.Reset()
			m.fileInput.Blur()
			m.textarea.Focus()
			m.statusMsg = "Attachment cancelled."
			m.statusIsError = false
			return m, clearStatusCmd(5 * time.Second), true
		case "enter":
			path := strings.TrimSpace(m.fileInput.Value())
			m.fileInput.Reset()
			m.fileInput.Blur()
			if path != "" {
				return m, func() tea.Msg { return processFile(path) }, true
			}
			m.state = stateChat
			m.focusMode = "textarea"
			m.swapIndex = -1
			m.textarea.Focus()
			return m, nil, true
		}
		var cmd tea.Cmd
		m.fileInput, cmd = m.fileInput.Update(msg)
		return m, cmd, true
	}

	if m.state == stateAttachmentList {
		switch msg.String() {
		case "esc", "ctrl+s":
			m.state = stateChat
			m.focusMode = "textarea"
			m.textarea.Focus()
		case "up", "k":
			if m.attachCursor > 0 {
				m.attachCursor--
			}
		case "down", "j":
			if m.attachCursor < len(m.attachments)-1 {
				m.attachCursor++
			}
		case "X":
			if len(m.attachments) > 0 {
				m.attachments = append(m.attachments[:m.attachCursor], m.attachments[m.attachCursor+1:]...)
				if m.attachCursor >= len(m.attachments) && m.attachCursor > 0 {
					m.attachCursor--
				}
				m.statusMsg = "Attachment deleted."
				cmds = append(cmds, clearStatusCmd(5*time.Second))
			}
		case "S":
			if len(m.attachments) > 0 {
				m.swapIndex = m.attachCursor
				m.state = stateFileAttach
				m.fileInput.Focus()
			}
		case "V":
			if len(m.attachments) > 0 {
				a := m.attachments[m.attachCursor]
				if a.IsImage {
					cmds = append(cmds, m.viewImage(imageRef{Name: a.Name, Path: a.Path}))
				} else {
					m.statusMsg = "Only images can be viewed."
					m.statusIsError = true
					cmds = append(cmds, clearStatusCmd(5*time.Second))
				}
			}
		case "N":
			if len(m.attachments) > 0 {
				a := m.attachments[m.attachCursor]
				if a.IsImage || !textExts[strings.ToLower(filepath.Ext(a.Path))] {
					m.statusMsg = "Editing is only available for plain-text attachments."
					m.statusIsError = true
					cmds = append(cmds, clearStatusCmd(5*time.Second))
				} else {
					cmds = append(cmds, editInNano(a.Path, m.attachCursor))
				}
			}
		}
		return m, tea.Batch(cmds...), true
	}

	if m.state == stateSettings {
		next, swallow, open := konamiStep(m.konami, msg.String())
		m.konami = next
		if open {
			m.openConsole()
			return m, nil, true
		}
		if swallow {
			return m, nil, true
		}
		switch msg.String() {
		case "esc":
			m.closeSettings()
			m.statusMsg = "Settings cancelled."
			m.statusIsError = false
			return m, clearStatusCmd(5 * time.Second), true
		case "ctrl+s":
			cmd := m.saveSettings()
			return m, cmd, true
		case "tab", "shift+tab":
			if msg.String() == "tab" {
				m.settingFocus = (m.settingFocus + 1) % 5
			} else {
				m.settingFocus = (m.settingFocus + 4) % 5
			}
			m.focusSetting()
			return m, nil, true
		case "enter":
			// In the system prompt Enter is a newline. On the other fields it moves
			// to the next one, and on the last field it saves.
			if m.settingFocus == 4 {
				cmd := m.saveSettings()
				return m, cmd, true
			}
			if m.settingFocus != 0 {
				m.settingFocus++
				m.focusSetting()
				return m, nil, true
			}
		}
		var cmd tea.Cmd
		if m.settingFocus == 0 {
			m.promptInput, cmd = m.promptInput.Update(msg)
		} else {
			i := m.settingFocus - 1
			m.settingInputs[i], cmd = m.settingInputs[i].Update(msg)
		}
		return m, cmd, true
	}

	if m.state == stateHistory {
		if m.historyRename {
			switch msg.String() {
			case "esc":
				m.historyRename = false
				m.historyRenameIn.Blur()
				return m, nil, true
			case "enter":
				return m, m.renameHistoryFile(), true
			}
			var cmd tea.Cmd
			m.historyRenameIn, cmd = m.historyRenameIn.Update(msg)
			return m, cmd, true
		}
		if m.historyTyping {
			switch msg.String() {
			case "esc":
				m.historyTyping = false
				m.historyFilterIn.Blur()
				m.historyFilterIn.SetValue("")
				m.historyFilter = ""
				m.historyCursor = 0
			case "enter":
				m.historyTyping = false
				m.historyFilterIn.Blur()
			case "up":
				m.moveHistoryCursor(-1)
			case "down":
				m.moveHistoryCursor(1)
			default:
				var cmd tea.Cmd
				m.historyFilterIn, cmd = m.historyFilterIn.Update(msg)
				m.historyFilter = m.historyFilterIn.Value()
				m.historyCursor = 0
				return m, cmd, true
			}
			return m, nil, true
		}
		if m.historyConfirm {
			switch msg.String() {
			case "y", "Y":
				return m, m.deleteHistoryFile(), true
			case "n", "N", "esc":
				m.historyConfirm = false
			}
			return m, nil, true
		}
		switch msg.String() {
		case "esc":
			if m.historyFilter != "" {
				m.historyFilter = ""
				m.historyFilterIn.SetValue("")
				m.historyCursor = 0
				break
			}
			m.state = stateChat
			m.focusMode = "list"
		case "up", "k":
			m.moveHistoryCursor(-1)
		case "down", "j":
			m.moveHistoryCursor(1)
		case "/":
			m.historyTyping = true
			m.historyFilterIn.SetValue(m.historyFilter)
			m.historyFilterIn.Focus()
		case "r":
			if vis := m.visibleHistory(); len(vis) > 0 {
				m.historyRename = true
				name := filepath.Base(vis[m.historyCursor])
				name = strings.TrimSuffix(name, filepath.Ext(name))
				m.historyRenameIn.SetValue(name)
				m.historyRenameIn.Focus()
			}
		case "delete", "d":
			if len(m.visibleHistory()) > 0 {
				m.historyConfirm = true
			}
		case "enter":
			if vis := m.visibleHistory(); len(vis) > 0 {
				data, err := os.ReadFile(vis[m.historyCursor])
				// Decode into a fresh slice: reusing m.messages kept its old backing
				// array, so fields a saved chat does not have (thinking, context)
				// leaked in from the chat that was open before.
				var loaded []ChatMessage
				if err == nil {
					err = json.Unmarshal(data, &loaded)
				}
				m.state = stateChat
				m.focusMode = "list"
				if err != nil {
					m.statusMsg = "Failed to load history: " + err.Error()
					m.statusIsError = true
				} else {
					if len(loaded) == 0 {
						loaded = []ChatMessage{{Role: "System", Content: "Loaded an empty history."}}
					}
					m.messages = loaded
					m.renderedCache = nil
					m.selectedMsg = len(m.messages) - 1
					m.autoScroll = true
					m.updateViewport()
					m.viewport.GotoBottom()
					m.statusMsg = "Loaded history."
					m.statusIsError = false
				}
				cmds = append(cmds, clearStatusCmd(5*time.Second))
			}
		}
		return m, tea.Batch(cmds...), true
	}

	if m.state == stateSnippets {
		next, cmd := m.updateSnippetsKey(msg)
		return next, cmd, true
	}
	if m.state == stateAPIKeys {
		switch msg.String() {
		case "esc":
			m.closeKeys()
			return m, nil, true
		case "ctrl+s":
			cmd := m.saveKeys()
			return m, cmd, true
		case "tab", "down":
			m.keyFocus = (m.keyFocus + 1) % 3
			m.focusKey()
			return m, nil, true
		case "shift+tab", "up":
			m.keyFocus = (m.keyFocus + 2) % 3
			m.focusKey()
			return m, nil, true
		case "enter":
			if m.keyFocus == 2 {
				cmd := m.saveKeys()
				return m, cmd, true
			}
			m.keyFocus++
			m.focusKey()
			return m, nil, true
		}
		var cmd tea.Cmd
		m.keyInputs[m.keyFocus], cmd = m.keyInputs[m.keyFocus].Update(msg)
		return m, cmd, true
	}
	if m.state == stateExplorer {
		next, cmd := m.updateExplorerKey(msg)
		return next, cmd, true
	}

	if m.state == stateModelPull {
		switch m.pullStep {
		case pullBlocked:
			// No bypass: the download never starts from here.
			// Late space answers are ignored by phase.
			switch msg.String() {
			case "r", "R":
				m.pullErr = ""
				m.pullStep = pullCheckingSpace
				return m, checkDiskSpaceCmd(), true
			case "esc":
				m.pullStep = pullInput
				m.focusPull()
			}
			return m, nil, true
		case pullCheckingSpace:
			if msg.String() == "esc" {
				// Only reachable before the first check answered;
				// the late answer is ignored by phase.
				m.pullStep = pullInput
				m.focusPull()
			}
			return m, nil, true
		case pullChecking:
			if msg.String() == "esc" {
				m.pullStep = pullInput
				m.focusPull()
			}
			return m, nil, true
		case pullConfirm:
			switch msg.String() {
			case "y", "Y":
				ctx, cancel := context.WithCancel(context.Background())
				ch := make(chan pullEvent)
				m.pullCancel = cancel
				m.pullChan = ch
				m.pullStep = pullDownloading
				m.pullDone = 0
				m.pullTotal = m.pullSize
				m.pullStatus = "starting"
				m.pullSuccess = false
				m.expPhase = expTags // explorer is done; pull screen took over
				m.pullStart = time.Now()
				return m, tea.Batch(startPull(ctx, m.host, m.pullModel, m.pullSize, ch), waitForPull(ch)), true
			case "n", "N", "esc":
				m.pullStep = pullInput
				m.focusPull()
			}
			return m, nil, true
		case pullDownloading:
			if msg.String() == "esc" {
				if m.pullCancel != nil {
					m.pullCancel()
				}
				m.pullChan = nil // ignore anything still in flight
				m.pullStep = pullInput
				m.pullErr = "Download cancelled. What was already downloaded is kept and resumes next time."
				m.focusPull()
			}
			return m, nil, true
		}

		// pullInput: typing the model name and the parameters/tag
		switch msg.String() {
		case "esc":
			for k := range m.pullInputs {
				m.pullInputs[k].Blur()
			}
			m.state = stateSelectModel
			return m, nil, true
		case "tab", "shift+tab", "up", "down":
			m.pullFocus = 1 - m.pullFocus
			m.focusPull()
			return m, nil, true
		case "enter":
			if m.pullFocus == 0 {
				m.pullFocus = 1
				m.focusPull()
				return m, nil, true
			}
			name := strings.ToLower(strings.TrimSpace(m.pullInputs[0].Value()))
			tag := strings.ToLower(strings.TrimSpace(m.pullInputs[1].Value()))
			if tag == "" {
				tag = "latest"
			}
			if !validModelPart(name, true) || !validModelPart(tag, false) {
				m.pullErr = "Names can only use letters, numbers and . _ - (plus / for user models)."
				return m, nil, true
			}
			m.pullErr = ""
			m.pullModel = name + ":" + tag
			m.pullStep = pullChecking
			return m, checkRegistry(m.pullModel), true
		}
		var cmd tea.Cmd
		m.pullInputs[m.pullFocus], cmd = m.pullInputs[m.pullFocus].Update(msg)
		return m, cmd, true
	}
	return m, tea.Batch(cmds...), false
}
