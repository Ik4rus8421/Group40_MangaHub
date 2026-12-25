package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/gorilla/websocket"
	"github.com/rivo/tview"
)

var (
	app         *tview.Application
	pages       *tview.Pages
	httpBaseURL = envOr("HTTP_BASE_URL", "http://localhost:8080")
	tcpAddr     = envOr("TCP_ADDR", "localhost:9090")
	udpAddr     = envOr("UDP_ADDR", "localhost:9091")

	token    string
	userID   int64
	username string

	tcpConn net.Conn
	udpConn *net.UDPConn
	wsConn  *websocket.Conn

	statusText *tview.TextView
	notifText  *tview.TextView
	chatView   *tview.TextView

	selectedMangaID string

	libraryRefreshFunc func()
)

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func main() {
	app = tview.NewApplication()
	pages = tview.NewPages()

	notifText = tview.NewTextView().SetDynamicColors(true).SetText("Notifications: none")
	notifText.SetBorder(true).SetTitle(" Alerts (UDP) ")

	statusText = tview.NewTextView().SetText("Disconnected")
	statusText.SetBorder(true).SetTitle(" Status ")

	pages.AddPage("login", buildLoginPage(), true, true)
	pages.AddPage("main", buildMainPage(), true, false)
	pages.AddPage("search", buildSearchPage(), true, false)
	pages.AddPage("library", buildLibraryPage(), true, false)
	pages.AddPage("chat", buildChatPage(), true, false)

	root := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(pages, 0, 1, true).
		AddItem(tview.NewFlex().
			AddItem(statusText, 0, 1, false).
			AddItem(notifText, 0, 1, false), 4, 0, false)

	if err := app.SetRoot(root, true).Run(); err != nil {
		log.Fatal(err)
	}
}

func buildLoginPage() tview.Primitive {
	form := tview.NewForm()
	form.SetBorder(true).SetTitle(" MangaHub Login / Register ")

	usernameInput := tview.NewInputField().SetLabel("Username: ")
	passwordInput := tview.NewInputField().SetLabel("Password: ").SetMaskCharacter('*')

	form.AddFormItem(usernameInput)
	form.AddFormItem(passwordInput)

	form.AddButton("Login", func() {
		u := usernameInput.GetText()
		p := passwordInput.GetText()
		if u == "" || p == "" {
			statusText.SetText("Username/Password cannot be empty")
			return
		}
		resp, err := httpPost("/api/auth/login", map[string]string{
			"username": u, "password": p,
		}, "")
		if err != nil {
			statusText.SetText("Login error: " + err.Error())
			return
		}
		token = resp["token"].(string)
		username = u
		userID = int64(resp["user_id"].(float64))
		statusText.SetText(fmt.Sprintf("Logged in as %s (ID: %d)", username, userID))
		startNetworkListeners()
		pages.SwitchToPage("main")
	})

	form.AddButton("Register", func() {
		u := usernameInput.GetText()
		p := passwordInput.GetText()
		_, err := httpPost("/api/auth/register", map[string]string{
			"username": u, "password": p,
		}, "")
		if err != nil {
			statusText.SetText("Register error: " + err.Error())
			return
		}
		statusText.SetText("Registered! Please login.")
	})

	form.AddButton("Quit", func() {
		app.Stop()
	})

	return form
}

func buildMainPage() tview.Primitive {
	menu := tview.NewList().ShowSecondaryText(false)
	menu.SetBorder(true).SetTitle(" MangaHub Menu ")

	menu.AddItem("1. Search Manga (HTTP -> gRPC)", "", '1', func() {
		pages.SwitchToPage("search")
	})
	menu.AddItem("2. My Library & Progress (TCP Sync)", "", '2', func() {
		if libraryRefreshFunc != nil {
			libraryRefreshFunc()
		}
		pages.SwitchToPage("library")
	})
	menu.AddItem("3. Live Chat (WebSocket)", "", '3', func() {
		pages.SwitchToPage("chat")
	})
	menu.AddItem("4. Quit", "", 'q', func() {
		app.Stop()
	})

	return menu
}

func buildSearchPage() tview.Primitive {
	searchInput := tview.NewInputField().SetLabel("Search title: ")
	resultList := tview.NewList()
	detailsBox := tview.NewTextView().SetDynamicColors(true)

	searchForm := tview.NewFlex().SetDirection(tview.FlexColumn).
		AddItem(searchInput, 0, 1, true)

	split := tview.NewFlex().SetDirection(tview.FlexColumn).
		AddItem(resultList, 0, 1, true).
		AddItem(detailsBox, 0, 1, false)

	root := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(searchForm, 3, 0, true).
		AddItem(split, 0, 1, true)

	root.SetBorder(true).SetTitle(" Search Manga (HTTP -> gRPC) ")

	searchInput.SetDoneFunc(func(key tcell.Key) {
		if key != tcell.KeyEnter {
			return
		}
		q := searchInput.GetText()
		resultList.Clear()
		detailsBox.SetText("Searching...")
		go func() {
			resp, err := httpGet("/api/manga?q="+q, token)
			if err != nil {
				app.QueueUpdateDraw(func() {
					detailsBox.SetText("Error: " + err.Error())
				})
				return
			}
			raw, _ := resp["results"].([]interface{})
			var parsed []map[string]interface{}
			for _, r := range raw {
				if m, ok := r.(map[string]interface{}); ok {
					parsed = append(parsed, m)
				}
			}
			app.QueueUpdateDraw(func() {
				resultList.Clear()
				for _, m := range parsed {
					id := fmt.Sprintf("%v", m["id"])
					title := fmt.Sprintf("%v", m["title"])
					author := fmt.Sprintf("%v", m["author"])
					desc := fmt.Sprintf("%v", m["description"])
					total := m["total_chapters"]
					resultList.AddItem(title, author, 0, func() {
						selectedMangaID = id
						detailsBox.SetText(fmt.Sprintf(
							"[yellow]ID:[white] %s\n[yellow]Title:[white] %s\n[yellow]Author:[white] %s\n[yellow]Total Chapters:[white] %v\n[yellow]Description:[white] %s\n\n[green]Press 'a' to Add to Library",
							id, title, author, total, desc,
						))
					})
				}
				if len(parsed) == 0 {
					detailsBox.SetText("No results found.")
				} else {
					app.SetFocus(resultList)
				}
			})
		}()
	})

	root.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Rune() == '/' {
			app.SetFocus(searchInput)
			return nil
		}
		if event.Key() == tcell.KeyEscape {
			pages.SwitchToPage("main")
			return nil
		}
		return event
	})

	resultList.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Rune() == 'a' {
			if selectedMangaID != "" {
				go func() {
					_, err := httpPost("/api/library", map[string]string{
						"manga_id": selectedMangaID,
						"status":   "reading",
					}, token)
					app.QueueUpdateDraw(func() {
						if err != nil {
							detailsBox.SetText("Add failed: " + err.Error())
						} else {
							detailsBox.SetText(fmt.Sprintf("[green]Added %s to library!", selectedMangaID))
						}
					})
				}()
			}
			return nil
		}
		return event
	})

	return root
}

func buildLibraryPage() tview.Primitive {
	list := tview.NewList()
	list.SetBorder(true).SetTitle(" My Library (Press 'u' to update progress, 'r' to refresh, Esc to back) ")

	refreshLibrary := func() {
		go func() {
			resp, err := httpGet("/api/library", token)
			if err != nil {
				app.QueueUpdateDraw(func() {
					statusText.SetText("Library refresh error: " + err.Error())
				})
				return
			}
			lib, _ := resp["library"].([]interface{})
			app.QueueUpdateDraw(func() {
				list.Clear()
				for _, item := range lib {
					m, ok := item.(map[string]interface{})
					if !ok {
						continue
					}
					mid := fmt.Sprintf("%v", m["manga_id"])
					ch := int(m["current_chapter"].(float64))
					ver := int64(m["version"].(float64))
					list.AddItem(fmt.Sprintf("%s - Ch.%d (v%d)", mid, ch, ver), "", 0, nil)
				}
				if len(lib) == 0 {
					statusText.SetText("Library is empty.")
				} else {
					statusText.SetText(fmt.Sprintf("Loaded %d item(s).", len(lib)))
				}
			})
		}()
	}

	libraryRefreshFunc = refreshLibrary

	list.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyEscape {
			pages.SwitchToPage("main")
			return nil
		}
		if event.Rune() == 'r' {
			refreshLibrary()
			return nil
		}
		if event.Rune() == 'u' {
			idx := list.GetCurrentItem()
			if idx < 0 || list.GetItemCount() == 0 {
				statusText.SetText("Library is empty. Add a manga first.")
				return nil
			}
			text, _ := list.GetItemText(idx)
			parts := strings.Split(text, " - ")
			if len(parts) < 1 {
				return nil
			}
			mangaID := parts[0]

			input := tview.NewInputField().SetLabel("New Chapter: ")
			form := tview.NewForm()
			form.AddFormItem(input)
			form.AddButton("Save", func() {
				var ch int32
				fmt.Sscanf(input.GetText(), "%d", &ch)
				go func() {
					_, err := httpPut("/api/library/"+mangaID+"/progress",
						map[string]int32{"current_chapter": ch}, token)
					app.QueueUpdateDraw(func() {
						pages.RemovePage("modal")
						if err != nil {
							statusText.SetText("Update failed: " + err.Error())
						} else {
							statusText.SetText(fmt.Sprintf("Updated %s to Ch.%d", mangaID, ch))
							refreshLibrary()
						}
					})
				}()
			})
			form.AddButton("Cancel", func() {
				pages.RemovePage("modal")
			})
			form.SetBorder(true).SetTitle(" Update Progress for " + mangaID + " ")
			pages.AddPage("modal", modalCenter(form, 40, 10), true, true)
			app.SetFocus(form)
			return nil
		}
		return event
	})

	return list
}

func buildChatPage() tview.Primitive {
	roomInput := tview.NewInputField().SetLabel("Room: ").SetText("general")
	msgInput := tview.NewInputField().SetLabel("Message: ")

	// Enter ở ô Room -> gửi join phòng và chuyển xuống ô Message
	roomInput.SetDoneFunc(func(key tcell.Key) {
		if key == tcell.KeyEnter {
			room := roomInput.GetText()
			if wsConn != nil && room != "" {
				payload, _ := json.Marshal(map[string]string{
					"type": "join", "room": room, "text": "",
				})
				_ = wsConn.WriteMessage(websocket.TextMessage, payload)
			}
			app.SetFocus(msgInput)
		}
	})

	// Enter ở ô Message -> gửi tin nhắn
	msgInput.SetDoneFunc(func(key tcell.Key) {
		if key != tcell.KeyEnter {
			return
		}
		text := msgInput.GetText()
		if text == "" {
			return
		}
		room := roomInput.GetText()
		if wsConn != nil {
			payload, _ := json.Marshal(map[string]string{
				"type": "chat", "room": room, "text": text,
			})
			_ = wsConn.WriteMessage(websocket.TextMessage, payload)
			msgInput.SetText("")
		}
	})

	chatView = tview.NewTextView().SetDynamicColors(true).SetScrollable(true)
	chatView.SetBorder(true).SetTitle(" Live Chat (WebSocket) ")

	top := tview.NewFlex().SetDirection(tview.FlexColumn).
		AddItem(roomInput, 0, 1, true)
	bottom := tview.NewFlex().SetDirection(tview.FlexColumn).
		AddItem(msgInput, 0, 1, true)

	root := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(top, 3, 0, true).
		AddItem(chatView, 0, 1, true).
		AddItem(bottom, 3, 0, true)

	root.SetBorder(true).SetTitle(" Discussion Room (Esc to back) ")

	root.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyEscape {
			pages.SwitchToPage("main")
			return nil
		}
		return event
	})

	app.SetFocus(msgInput)
	return root
}

func startNetworkListeners() {
	// TCP
	go func() {
		conn, err := net.Dial("tcp", tcpAddr)
		if err != nil {
			app.QueueUpdateDraw(func() {
				statusText.SetText("TCP dial error: " + err.Error())
			})
			return
		}
		tcpConn = conn
		authMsg, _ := json.Marshal(map[string]interface{}{
			"user_id": userID, "username": username,
		})
		_, _ = conn.Write(append(authMsg, '\n'))

		scanner := bufio.NewScanner(conn)
		for scanner.Scan() {
			var ev map[string]interface{}
			if err := json.Unmarshal(scanner.Bytes(), &ev); err != nil {
				continue
			}
			if ev["type"] == "progress_updated" {
				app.QueueUpdateDraw(func() {
					statusText.SetText(fmt.Sprintf("TCP Sync: %v updated to Ch.%v (v%v)",
						ev["manga_id"], ev["chapter"], ev["version"]))
					if libraryRefreshFunc != nil {
						libraryRefreshFunc()
					}
				})
			}
		}
	}()

	// UDP
	go func() {
		raddr, err := net.ResolveUDPAddr("udp", udpAddr)
		if err != nil {
			return
		}
		conn, err := net.DialUDP("udp", nil, raddr)
		if err != nil {
			return
		}
		udpConn = conn
		subMsg, _ := json.Marshal(map[string]interface{}{
			"type": "subscribe", "manga_id": "", "user_id": userID,
		})
		_, _ = conn.Write(subMsg)

		buf := make([]byte, 4096)
		for {
			n, err := conn.Read(buf)
			if err != nil {
				return
			}
			var ev map[string]interface{}
			if err := json.Unmarshal(buf[:n], &ev); err != nil {
				continue
			}
			if ev["type"] == "new_chapter" {
				app.QueueUpdateDraw(func() {
					notifText.SetText(fmt.Sprintf("[green]New Chapter![white] %v -> Ch.%v",
						ev["manga_id"], ev["chapter"]))
				})
			}
		}
	}()

	// WebSocket
	go func() {
		wsURL := strings.Replace(httpBaseURL, "http://", "ws://", 1) + "/ws?token=" + token
		conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
		if err != nil {
			app.QueueUpdateDraw(func() {
				statusText.SetText("WS error: " + err.Error())
			})
			return
		}
		wsConn = conn

		// Tự động join phòng mặc định "general" ngay khi kết nối
		joinPayload, _ := json.Marshal(map[string]string{
			"type": "join", "room": "general", "text": "",
		})
		_ = conn.WriteMessage(websocket.TextMessage, joinPayload)

		for {
			_, data, err := conn.ReadMessage()
			if err != nil {
				return
			}
			var ev map[string]interface{}
			if err := json.Unmarshal(data, &ev); err != nil {
				continue
			}
			app.QueueUpdateDraw(func() {
				if chatView != nil {
					chatView.Write([]byte(fmt.Sprintf("[yellow]%v:[white] %v\n", ev["user"], ev["text"])))
				}
			})
		}
	}()
}

func modalCenter(p tview.Primitive, width, height int) tview.Primitive {
	return tview.NewFlex().
		AddItem(nil, 0, 1, false).
		AddItem(tview.NewFlex().SetDirection(tview.FlexRow).
			AddItem(nil, 0, 1, false).
			AddItem(p, height, 1, true).
			AddItem(nil, 0, 1, false), width, 1, true).
		AddItem(nil, 0, 1, false)
}

func httpPost(path string, payload interface{}, bearer string) (map[string]interface{}, error) {
	b, _ := json.Marshal(payload)
	req, _ := http.NewRequest("POST", httpBaseURL+path, bytes.NewBuffer(b))
	req.Header.Set("Content-Type", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, string(body))
	}
	var out map[string]interface{}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return out, nil
}

func httpGet(path string, bearer string) (map[string]interface{}, error) {
	req, _ := http.NewRequest("GET", httpBaseURL+path, nil)
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, string(body))
	}
	var out map[string]interface{}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return out, nil
}

func httpPut(path string, payload interface{}, bearer string) (map[string]interface{}, error) {
	b, _ := json.Marshal(payload)
	req, _ := http.NewRequest("PUT", httpBaseURL+path, bytes.NewBuffer(b))
	req.Header.Set("Content-Type", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, string(body))
	}
	var out map[string]interface{}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return out, nil
}