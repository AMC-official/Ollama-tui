package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/atotto/clipboard"
	tea "github.com/charmbracelet/bubbletea"
)

// updateKeyB handles the keys of the model screen and the chat screen.
// The other screens are handled by updateKeyA (input.go): Update calls that
// one first and comes here when it reports handled=false.
func (m model) updateKeyB(msg tea.KeyMsg, cmds []tea.Cmd) (tea.Model, tea.Cmd) {
	if m.state == stateSelectModel {
		// A delete is waiting for y/n.
		if m.deleteTarget != "" {
			switch msg.String() {
			case "y", "Y":
				name := m.deleteTarget
				m.deleteTarget = ""
				return m, deleteModel(m.host, name)
			case "n", "N", "esc":
				m.deleteTarget = ""
			}
			return m, nil
		}
		// Typing in the filter box.
		if m.filterMode {
			switch msg.String() {
			case "esc":
				m.filterMode = false
				m.filterInput.Blur()
				m.filterInput.SetValue("")
				m.filter = ""
				m.moveCursor(0)
				return m, nil
			case "enter":
				m.filterMode = false
				m.filterInput.Blur()
				return m, nil
			case "up":
				m.moveCursor(-1)
				return m, nil
			case "down":
				m.moveCursor(1)
				return m, nil
			}
			var cmd tea.Cmd
			m.filterInput, cmd = m.filterInput.Update(msg)
			m.filter = m.filterInput.Value()
			m.moveCursor(0)
			return m, cmd
		}
		switch msg.String() {
		case "up", "k":
			m.moveCursor(-1)
		case "down", "j":
			m.moveCursor(1)
		case ":":
			m.openConsole()
			return m, nil
		case "/":
			m.filterMode = true
			m.filterInput.SetValue(m.filter)
			m.filterInput.Focus()
			return m, nil
		case "esc":
			if m.filter != "" {
				m.filter = ""
				m.filterInput.SetValue("")
				m.moveCursor(0)
			}
		case "ctrl+b":
			// Ollama -> OpenRouter -> OpenAI -> Ollama ...
			cmd := m.switchBackend()
			return m, cmd
		case "ctrl+r":
			// Try loading the list again: server started, key added, network back...
			cmd := m.reloadModels()
			return m, cmd
		case "ctrl+k":
			m.openKeys()
			return m, nil
		case "ctrl+p":
			if m.isCloud() {
				cmd := m.localOnlyStatus()
				return m, cmd
			}
			m.openPull()
			return m, nil
		case "ctrl+e":
			if m.isCloud() {
				cmd := m.localOnlyStatus()
				return m, cmd
			}
			m.openExplorer()
			return m, fetchExplorerList("")
		case "delete", "d":
			// Ask first.
			if m.isCloud() {
				cmd := m.localOnlyStatus()
				return m, cmd
			}
			m.moveCursor(0)
			if len(m.visibleModels()) > 0 {
				m.deleteTarget = m.models[m.cursor]
			}
		case "shift+delete", "D":
			// No questions asked.
			if m.isCloud() {
				cmd := m.localOnlyStatus()
				return m, cmd
			}
			m.moveCursor(0)
			if len(m.visibleModels()) > 0 {
				return m, deleteModel(m.host, m.models[m.cursor])
			}
		case "ctrl+h":
			if m.isCloud() {
				cmd := m.localOnlyStatus()
				return m, cmd
			}
			m.state = stateHostInput
			m.hostInput.SetValue(m.host)
			m.hostInput.Focus()
			return m, nil
		case "enter":
			m.moveCursor(0) // make sure the selection is one the filter shows
			if len(m.models) == 0 || len(m.visibleModels()) == 0 {
				return m, nil // nothing to select (e.g. the host was unreachable)
			}
			// Cloud models need a key before the first message (a server of
			// your own may not need one).
			if m.isCloud() && m.apiKey() == "" && !m.customOpenAI() {
				m.openKeys()
				m.statusMsg = "Add your " + backendLabel(m.backend) + " API key first."
				m.statusIsError = true
				return m, clearStatusCmd(5 * time.Second)
			}
			m.state = stateChat
			m.focusMode = "textarea"
			m.selectedMsg = -1
			m.autoScroll = true
			m.filter = ""
			m.filterMode = false
			m.filterInput.SetValue("")

			if m.isSwitchingModel {
				m.messages = append(m.messages, ChatMessage{Role: "System", Content: fmt.Sprintf("Switched model to: %s", m.models[m.cursor])})
				m.isSwitchingModel = false
			} else if len(m.messages) == 0 {
				m.messages = append(m.messages, ChatMessage{Role: "System", Content: fmt.Sprintf("Loaded model: %s", m.models[m.cursor])})
			}

			m.updateViewport()
			m.textarea.Focus()
			if m.isCloud() {
				m.applyCaps(m.cloudCaps(m.models[m.cursor]))
			} else {
				cmds = append(cmds, fetchCapabilities(m.host, m.models[m.cursor]))
			}
			// Offer the chat the last run saved, once, for the same model.
			// It comes before the first message, so nothing is written over.
			if !m.sessionAsked && len(m.messages) <= 1 {
				if s := m.sessionFor(); s != nil {
					m.resume = s
					m.sessionAsked = true
					m.state = stateResume
				}
			}
		}
		return m, tea.Batch(cmds...)
	}

	if m.state == stateChat {
		if msg.String() == "alt+s" && m.isThinking {
			if m.cancelStream != nil {
				m.cancelStream()
			}
			m.streamChan = nil // anything still in flight is ignored
			m.pendingCalls = nil
			m.isThinking = false
			if last := len(m.messages) - 1; last >= 0 && m.messages[last].Role == "AI" {
				m.messages[last].Content += " [Stopped by user]"
				m.messages[last].Elapsed = formatDuration(time.Since(m.genStart))
			}
			m.saveSession()
			m.updateViewport()
			return m, nil
		}

		if msg.String() == "tab" || msg.String() == "esc" {
			if m.focusMode == "textarea" {
				m.focusMode = "list"
				m.textarea.Blur()
				if m.selectedMsg == -1 {
					m.selectedMsg = len(m.messages) - 1
				}
			} else {
				m.focusMode = "textarea"
				m.textarea.Focus()
			}
			m.updateViewport()
			return m, nil
		}

		if msg.String() == "ctrl+t" {
			if m.supportsThinking {
				m.useThinking = !m.useThinking
				m.statusMsg = fmt.Sprintf("Thinking: %v", m.useThinking)
				cmds = append(cmds, clearStatusCmd(3*time.Second))
			} else {
				m.statusMsg = "Sorry, this model does not support Thinking."
				m.statusIsError = true
				cmds = append(cmds, clearStatusCmd(5*time.Second))
			}
			return m, tea.Batch(cmds...)
		}
		if msg.String() == "ctrl+y" {
			if m.supportsTools {
				m.useTools = !m.useTools
				m.statusMsg = fmt.Sprintf("Tools: %v", m.useTools)
				cmds = append(cmds, clearStatusCmd(3*time.Second))
			} else {
				m.statusMsg = "Sorry, this model does not support Tools."
				m.statusIsError = true
				cmds = append(cmds, clearStatusCmd(5*time.Second))
			}
			return m, tea.Batch(cmds...)
		}

		if msg.String() == "alt+t" {
			m.showThinking = !m.showThinking
			m.statusMsg = fmt.Sprintf("Show Thinking: %v", m.showThinking)
			cmds = append(cmds, clearStatusCmd(3*time.Second))
			m.updateViewport()
			return m, tea.Batch(cmds...)
		}

		if m.focusMode == "list" {
			switch msg.String() {
			case "up", "k":
				if m.selectedMsg > 0 {
					m.selectedMsg--
					m.autoScroll = false
					m.updateViewport()
				}
			case "down", "j":
				if m.selectedMsg < len(m.messages)-1 {
					m.selectedMsg++
					if m.selectedMsg == len(m.messages)-1 {
						m.autoScroll = true
					}
					m.updateViewport()
				}
			case "z", "w":
				m.viewport.LineUp(1)
				m.autoScroll = false
			case "s":
				m.viewport.LineDown(1)
				m.autoScroll = m.viewport.AtBottom() // back at the bottom: follow the reply again
			case "C":
				if m.selectedMsg >= 0 && m.selectedMsg < len(m.messages) {
					if err := clipboard.WriteAll(m.messages[m.selectedMsg].Content); err != nil {
						m.statusMsg = "Copy failed: " + err.Error() + " (is xclip installed?)"
						m.statusIsError = true
					} else {
						m.statusMsg = "Copied to clipboard!"
						m.statusIsError = false
					}
					cmds = append(cmds, clearStatusCmd(5*time.Second))
				}
			case "V":
				if ref, ok := m.imageForMessage(m.selectedMsg); ok {
					cmds = append(cmds, m.viewImage(ref))
				} else {
					m.statusMsg = "No images in this chat."
					m.statusIsError = true
					cmds = append(cmds, clearStatusCmd(5*time.Second))
				}
			// N / S / B / Ctrl+O change the conversation, so they are blocked while
			// a reply is streaming: a late chunk would land in the wrong chat.
			case "N":
				if m.isThinking {
					cmds = append(cmds, m.setBusyStatus())
					break
				}
				m.messages = []ChatMessage{{Role: "System", Content: fmt.Sprintf("Started new chat with %s", m.models[m.cursor])}}
				clearSession() // the old chat must not be offered next time
				m.selectedMsg = 0
				m.autoScroll = true
				m.updateViewport()
				m.statusMsg = "Started new chat."
				m.statusIsError = false
				cmds = append(cmds, clearStatusCmd(5*time.Second))
			case "S":
				if m.isThinking {
					cmds = append(cmds, m.setBusyStatus())
					break
				}
				m.state = stateSelectModel
				m.isSwitchingModel = true
			case ":":
				m.openConsole()
			case "P":
				m.openSettings()
			case "J":
				dir := historyDir()
				filename := fmt.Sprintf("chat_%s.json", time.Now().Format("20060102_150405"))
				data, _ := json.MarshalIndent(m.messages, "", "  ")
				err := os.MkdirAll(dir, 0755)
				if err == nil {
					err = os.WriteFile(filepath.Join(dir, filename), data, 0644)
				}
				if err != nil {
					m.statusMsg = "Save failed: " + err.Error()
					m.statusIsError = true
				} else {
					m.statusMsg = "Saved: " + filename
					m.statusIsError = false
				}
				cmds = append(cmds, clearStatusCmd(5*time.Second))
			case "B":
				if m.isThinking {
					cmds = append(cmds, m.setBusyStatus())
					break
				}
				if m.selectedMsg >= 0 && m.selectedMsg < len(m.messages) {
					m.messages = m.messages[:m.selectedMsg+1]
					m.messages = append(m.messages, ChatMessage{Role: "System", Content: "--- Branched from here ---"})
					m.selectedMsg = len(m.messages) - 1
					m.autoScroll = true
					m.saveSession()
					m.updateViewport()
					m.statusMsg = "Branched chat."
					m.statusIsError = false
					cmds = append(cmds, clearStatusCmd(5*time.Second))
				}
			case "ctrl+o":
				if m.isThinking {
					cmds = append(cmds, m.setBusyStatus())
					break
				}
				return m, loadHistoryFiles
			case "ctrl+l":
				if len(m.attachments) > 0 {
					m.state = stateAttachmentList
					m.attachCursor = 0
				}
			}
			return m, tea.Batch(cmds...)
		}

		if m.focusMode == "textarea" && !m.isThinking {
			var cmd tea.Cmd

			if msg.String() == "ctrl+f" {
				m.state = stateFileAttach
				m.swapIndex = -1
				m.textarea.Blur()
				m.fileInput.Focus()
				return m, nil
			}
			if msg.String() == "ctrl+l" {
				if len(m.attachments) > 0 {
					m.state = stateAttachmentList
					m.attachCursor = 0
				}
				return m, nil
			}

			// Enter is handled before the textarea sees it: otherwise the textarea
			// inserts a newline first and every prompt is sent with a trailing "\n".
			// Alt+Enter and Ctrl+J (and Shift+Enter, in terminals that report it) add a new line.
			if isNewlineKey(msg.String()) {
				m.textarea, cmd = m.textarea.Update(tea.KeyMsg{Type: tea.KeyEnter})
				cmds = append(cmds, cmd)
				return m, tea.Batch(cmds...)
			}
			if msg.String() == "enter" {
				userPrompt := strings.TrimSpace(m.textarea.Value())
				if userPrompt == "" {
					return m, nil
				}

				// Text files become context for this message; images go along as images.
				var attachCtx strings.Builder
				var imageB64 []string
				for _, a := range m.attachments {
					if a.IsImage {
						imageB64 = append(imageB64, a.Base64)
					} else {
						attachCtx.WriteString(fmt.Sprintf("--- %s ---\n%s\n\n", a.Name, a.Text))
					}
				}
				ctxText := ""
				if attachCtx.Len() > 0 {
					ctxText = "Context from attached files:\n" + attachCtx.String()
				}

				m.messages = append(m.messages, ChatMessage{Role: "You", Content: userPrompt, Context: ctxText})
				for _, a := range m.attachments {
					if a.IsImage {
						m.messages = append(m.messages, ChatMessage{Role: "System", Content: imageNotePrefix + a.Name})
					} else {
						m.messages = append(m.messages, ChatMessage{Role: "System", Content: fmt.Sprintf("📎 Attached: %s", a.Name)})
					}
				}

				// The whole conversation is sent, not just the last prompt. It is
				// built here (on the UI goroutine) so the streaming goroutine never
				// touches m.messages while it is being updated.
				m.textarea.Reset()
				m.rememberImages(m.attachments) // so the picture can be shown again later
				m.attachments = nil

				// Everything the model should see is built inside beginReply.
				replyCmd := m.beginReply(imageB64, true, m.useTools)
				cmds = append(cmds, replyCmd)
				return m, tea.Batch(cmds...)
			}

			m.textarea, cmd = m.textarea.Update(msg)
			cmds = append(cmds, cmd)
		}
	}
	return m, tea.Batch(cmds...)
}
