// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

package i3

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/nekorg/pawbar/internal/logging"
)

const (
	ipcMagic                      = "i3-ipc"
	I3_IPC_MESSAGE_TYPE_SUBSCRIBE = 2
	IPC_GET_WORKSPACES            = 1
	msgTypeRunCommand             = 0
	msgTypeGetOutputs             = 3
	msgTypeGetTree                = 4

	maxBackoff = 30 * time.Second
	// dispatchTimeout bounds a fan-out send so one wedged consumer
	// cannot stall the whole event stream.
	dispatchTimeout = 5 * time.Second
)

// EventReconnect marks the synthetic events dispatched after the event
// socket reconnects; consumers refresh their cached state on any event,
// so these just need to flow through the normal channels.
const EventReconnect = "pawbar:reconnect"

type Service struct {
	mu        sync.RWMutex
	callbacks map[string][]chan<- interface{}
	running   bool
	stop      chan struct{}
}

type WinInfo struct {
	Class string `json:"class"`
	Title string `json:"title"`
}

type WsInfo struct {
	Focused    bool    `json:"focused"`
	WindowInfo WinInfo `json:"window_properties"`
}

type WsIdentity struct {
	Focused         bool     `json:"focused"`
	Urgent          bool     `json:"urgent"`
	ScratchpadState string   `json:"scratchpad_state"`
	Name            string   `json:"name"`
	Nodes           []WsInfo `json:"nodes"`
}

type I3Event struct {
	Change  string     `json:"change"`
	Current WsIdentity `json:"current"`
	Old     WsIdentity `json:"old"`
}

type Workspace struct {
	Id   int    `json:"num"`
	Name string `json:"name"`
	// Output is the monitor the workspace lives on.
	Output string `json:"output"`
	// Visible means displayed on its output; Focused means it also has
	// input focus, which only one workspace has at a time.
	Visible bool `json:"visible"`
	Focused bool `json:"focused"`
	Urgent  bool `json:"urgent"`
}

// Output is one monitor as i3/sway sees it.
type Output struct {
	Name             string `json:"name"`
	Active           bool   `json:"active"`
	Focused          bool   `json:"focused"`
	CurrentWorkspace string `json:"current_workspace"`
	Rect             struct {
		X, Y, Width, Height int
	} `json:"rect"`
}

type WindowProperties struct {
	Class string `json:"class"`
	Title string `json:"title"`
}

type I3Node struct {
	ID      int    `json:"id"`
	Type    string `json:"type"`
	Focused bool   `json:"focused"`
	// Focus is this container's children in focus order, most recent
	// first. Following it from an output leads to the window that output
	// is showing, whether or not the output itself has focus.
	Focus            []int             `json:"focus"`
	Nodes            []I3Node          `json:"nodes"`
	FloatingNodes    []I3Node          `json:"floating_nodes"`
	FullscreenMode   int               `json:"fullscreen_mode"`
	WindowProperties *WindowProperties `json:"window_properties"`
	Name             string            `json:"name"`
	AppId            string            `json:"app_id"`
	// sway only: pid, and shell is xwayland or xdg_shell
	Pid    int    `json:"pid"`
	Shell  string `json:"shell"`
	Sticky bool   `json:"sticky"`
	Layout string `json:"layout"`
}

type Container struct {
	ID   int    `json:"id"`
	Type string `json:"type"`
}

type I3WEvent struct {
	Change    string    `json:"change"`
	Container Container `json:"container"`
}

func (i *Service) Start() error {
	if i.running {
		return nil
	}

	if os.Getenv("I3SOCK") == "" && os.Getenv("SWAYSOCK") == "" {
		return fmt.Errorf("i3 or sway is not running")
	}

	i.callbacks = make(map[string][]chan<- interface{})
	i.stop = make(chan struct{})
	go i.run()
	i.running = true
	return nil
}

func (i *Service) Stop() error {
	if !i.running {
		return nil
	}
	i.running = false
	close(i.stop)
	return nil
}

func (i *Service) RegisterChannel(event string, ch chan<- interface{}) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.callbacks[event] = append(i.callbacks[event], ch)
}

// UnregisterChannel removes ch from every event it was registered for.
func (i *Service) UnregisterChannel(ch chan<- interface{}) {
	i.mu.Lock()
	defer i.mu.Unlock()
	for ev, chans := range i.callbacks {
		i.callbacks[ev] = slices.DeleteFunc(chans, func(c chan<- interface{}) bool { return c == ch })
	}
}

func (i *Service) dispatch(event string, v interface{}) {
	i.mu.RLock()
	chans := slices.Clone(i.callbacks[event])
	i.mu.RUnlock()
	for _, ch := range chans {
		select {
		case ch <- v:
		case <-time.After(dispatchTimeout):
			logging.Log.Error().Msgf("i3: consumer stuck, dropping %q event", event)
		case <-i.stop:
			return
		}
	}
}

func connectToI3() (net.Conn, error) {
	sockPath := os.Getenv("I3SOCK")
	if sockPath == "" {
		sockPath = os.Getenv("SWAYSOCK")
	}
	if sockPath == "" {
		return nil, fmt.Errorf("neither I3SOCK nor SWAYSOCK is set")
	}

	conn, err := net.Dial("unix", sockPath)
	if err != nil {
		return nil, fmt.Errorf("error connecting to i3 socket: %v", err)
	}

	return conn, nil
}

func sendI3Message(conn net.Conn, messageType uint32, payload []byte) error {
	header := make([]byte, 14)
	copy(header[:6], []byte(ipcMagic))
	binary.LittleEndian.PutUint32(header[6:10], uint32(len(payload)))
	binary.LittleEndian.PutUint32(header[10:14], messageType)

	sendMsg := append(header, payload...)

	if _, err := conn.Write(sendMsg); err != nil {
		return fmt.Errorf("failed to write data: %w", err)
	}
	return nil
}

func readI3Ack(conn net.Conn) (string, error) {
	const headerSize = 14
	ackHeader := make([]byte, headerSize)
	if _, err := io.ReadFull(conn, ackHeader); err != nil {
		return "", fmt.Errorf("error reading ack header: %v", err)
	}

	if string(ackHeader[0:6]) != "i3-ipc" {
		return "", fmt.Errorf("invalid magic in header: expected 'i3-ipc', got '%s'", string(ackHeader[0:6]))
	}

	ackLen := binary.LittleEndian.Uint32(ackHeader[6:10])
	ackPayload := make([]byte, ackLen)
	if _, err := io.ReadFull(conn, ackPayload); err != nil {
		return "", fmt.Errorf("error reading ack payload: %v", err)
	}

	return string(ackPayload), nil
}

func readResponse(conn net.Conn) (uint32, []byte, error) {
	responseHeader := make([]byte, 14)
	if _, err := io.ReadFull(conn, responseHeader); err != nil {
		return 13, nil, fmt.Errorf("error reading response header: %v", err)
	}
	if string(responseHeader[:6]) != "i3-ipc" {
		return 13, nil, fmt.Errorf("invalid response magic: expected '%s', got '%s'", ipcMagic, string(responseHeader[:6]))
	}

	payloadLength := binary.LittleEndian.Uint32(responseHeader[6:10])
	payloadData := make([]byte, payloadLength)

	responseType := binary.LittleEndian.Uint32(responseHeader[10:14])

	if _, err := io.ReadFull(conn, payloadData); err != nil {
		return 13, nil, fmt.Errorf("error reading payload data: %v", err)
	}

	return responseType, payloadData, nil
}

// run subscribes to the event stream and fans events out, reconnecting
// with backoff when the socket drops (compositor restart/reload).
func (i *Service) run() {
	defer logging.Recover("i3.run")

	backoff := time.Second
	first := true
	for {
		select {
		case <-i.stop:
			return
		default:
		}

		err := i.listen(&first)
		select {
		case <-i.stop:
			return
		default:
		}
		if err != nil {
			logging.Log.Error().Msgf("i3: event stream: %v (retry in %v)", err, backoff)
		} else {
			logging.Log.Warn().Msgf("i3: event socket closed; reconnecting in %v", backoff)
		}
		select {
		case <-i.stop:
			return
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, maxBackoff)
	}
}

// listen runs one subscribe-and-read session; it returns when the
// connection fails or the service stops.
func (i *Service) listen(first *bool) error {
	conn, err := connectToI3()
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()

	// Unblock the blocking reads when the service stops.
	watchDone := make(chan struct{})
	defer close(watchDone)
	go func() {
		select {
		case <-i.stop:
			_ = conn.Close()
		case <-watchDone:
		}
	}()

	// output events fire on monitor hotplug, which moves workspaces
	// between screens without any workspace event.
	subscription := []string{"window", "workspace", "output"}
	payload, err := json.Marshal(subscription)
	if err != nil {
		return fmt.Errorf("marshaling subscription payload: %w", err)
	}

	if err := sendI3Message(conn, I3_IPC_MESSAGE_TYPE_SUBSCRIBE, payload); err != nil {
		return err
	}

	ack, err := readI3Ack(conn)
	if err != nil {
		return err
	}
	logging.Log.Debug().Msgf("i3: subscription acknowledgment: %s", ack)

	if !*first {
		logging.Log.Info().Msg("i3: event socket reconnected")
		i.dispatch("workspaces", I3Event{Change: EventReconnect})
		i.dispatch("activeWindow", I3WEvent{Change: EventReconnect})
	}
	*first = false

	for {
		eventType, eventPayload, err := readResponse(conn)
		if err != nil {
			return err
		}

		switch eventType {
		case 0x80000000:
			var event I3Event
			if err := json.Unmarshal(eventPayload, &event); err != nil {
				logging.Log.Error().Msgf("i3: unmarshaling event: %v", err)
				continue
			}
			i.dispatch("workspaces", event)
		case 0x80000001: // output: a monitor appeared, went away or moved
			i.dispatch("workspaces", I3Event{Change: "output"})
			i.dispatch("activeWindow", I3WEvent{Change: "output"})
		case 0x80000003:
			var wevent I3WEvent
			if err := json.Unmarshal(eventPayload, &wevent); err != nil {
				logging.Log.Error().Msgf("i3: unmarshaling event: %v", err)
				continue
			}
			i.dispatch("activeWindow", wevent)
		}
	}
}

func GetWorkspaces() ([]Workspace, error) {
	payload, err := roundTrip(IPC_GET_WORKSPACES, nil)
	if err != nil {
		return nil, err
	}
	var workspaces []Workspace
	if err = json.Unmarshal(payload, &workspaces); err != nil {
		return nil, fmt.Errorf("unmarshaling workspaces: %w", err)
	}
	return workspaces, nil
}

// GetOutputs lists the monitors i3/sway knows about.
func GetOutputs() ([]Output, error) {
	payload, err := roundTrip(msgTypeGetOutputs, nil)
	if err != nil {
		return nil, err
	}
	var out []Output
	if err := json.Unmarshal(payload, &out); err != nil {
		return nil, fmt.Errorf("unmarshaling outputs: %w", err)
	}
	return out, nil
}

// RunCommand sends a command to i3/sway over the IPC socket. Shelling out
// to i3-msg would fail on sway, where only swaymsg exists.
func RunCommand(command string) error {
	_, err := roundTrip(msgTypeRunCommand, []byte(command))
	return err
}

// roundTrip sends one message on a fresh connection and returns the reply
// payload.
func roundTrip(msgType uint32, payload []byte) ([]byte, error) {
	conn, err := connectToI3()
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))

	if err := sendI3Message(conn, msgType, payload); err != nil {
		return nil, err
	}
	_, reply, err := readResponse(conn)
	if err != nil {
		return nil, err
	}
	return reply, nil
}

func GoToWorkspace(name string) {
	if err := RunCommand("workspace " + quoteCriteria(name)); err != nil {
		logging.Log.Error().Msgf("i3: workspace switch: %v", err)
	}
}

// FocusOutput moves focus to a monitor by name.
func FocusOutput(name string) error {
	return RunCommand("focus output " + quoteCriteria(name))
}

// quoteCriteria quotes a workspace or output name for a command: names
// can contain spaces, and i3 splits on them.
func quoteCriteria(name string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(name) + `"`
}

func GetActiveWorkspace() (Workspace, error) {
	workspaces, err := GetWorkspaces()
	if err != nil {
		return Workspace{}, err
	}
	for _, ws := range workspaces {
		if ws.Focused {
			return ws, nil
		}
	}
	return Workspace{}, nil
}

// WindowInfo is what the tree says about one window.
type WindowInfo struct {
	Class      string
	Title      string
	Workspace  string
	Pid        int
	Xwayland   bool
	Floating   bool
	Fullscreen bool
	Sticky     bool
	// Tabbed is a window in a tabbed or stacked container
	Tabbed bool
}

// WindowOn returns the window an output is showing, focused or not, or
// the focused window when output is "". ok is false for an empty
// workspace. Every container lists its children in focus order, so the
// window on screen is found by following that order down from the output
// instead of looking for the focused flag, which only the focused output
// has.
func WindowOn(output string) (w WindowInfo, ok bool, err error) {
	payload, err := roundTrip(msgTypeGetTree, nil)
	if err != nil {
		return w, false, err
	}
	var root I3Node
	if err := json.Unmarshal(payload, &root); err != nil {
		return w, false, fmt.Errorf("parsing tree: %w", err)
	}
	var leaf *I3Node
	if output == "" {
		leaf = findFocused(&root)
	} else if out := findOutput(&root, output); out != nil {
		leaf = out
	}
	if leaf == nil {
		return w, false, nil
	}
	leaf = followFocus(leaf)
	if leaf.Type == "workspace" || leaf.Type == "output" || leaf.Type == "root" {
		return w, false, nil
	}
	path := pathTo(&root, leaf)
	if path == nil {
		return w, false, nil
	}
	return describeWindow(path), true, nil
}

// describeWindow reads a window off the path from the root to it
func describeWindow(path []*I3Node) WindowInfo {
	leaf := path[len(path)-1]
	w := WindowInfo{
		Title:      leaf.Name,
		Class:      leaf.AppId,
		Pid:        leaf.Pid,
		Xwayland:   leaf.Shell == "xwayland",
		Fullscreen: leaf.FullscreenMode > 0,
		Sticky:     leaf.Sticky,
	}
	if p := leaf.WindowProperties; p != nil {
		// i3, and x11 windows under sway, have no app_id
		if w.Class == "" {
			w.Class = p.Class
		}
		if p.Title != "" {
			w.Title = p.Title
		}
	}
	for i, n := range path {
		switch n.Type {
		case "workspace":
			w.Workspace = n.Name
		case "floating_con":
			w.Floating = true
		}
		if i == len(path)-2 && (n.Layout == "tabbed" || n.Layout == "stacked") {
			w.Tabbed = true
		}
		// i3 puts sticky on the floating wrapper, sway on the window
		if n.Sticky && n.Type == "floating_con" {
			w.Sticky = true
		}
	}
	return w
}

func findFocused(n *I3Node) *I3Node {
	if n.Focused {
		return n
	}
	for i := range n.Nodes {
		if f := findFocused(&n.Nodes[i]); f != nil {
			return f
		}
	}
	for i := range n.FloatingNodes {
		if f := findFocused(&n.FloatingNodes[i]); f != nil {
			return f
		}
	}
	return nil
}

// pathTo returns the nodes from n down to target, both included
func pathTo(n, target *I3Node) []*I3Node {
	if n == target {
		return []*I3Node{n}
	}
	for _, kids := range [][]I3Node{n.Nodes, n.FloatingNodes} {
		for i := range kids {
			if p := pathTo(&kids[i], target); p != nil {
				return append([]*I3Node{n}, p...)
			}
		}
	}
	return nil
}

// WorkspaceWindows counts the windows on each workspace, by name.
func WorkspaceWindows() (map[string]int, error) {
	payload, err := roundTrip(msgTypeGetTree, nil)
	if err != nil {
		return nil, err
	}
	var root I3Node
	if err := json.Unmarshal(payload, &root); err != nil {
		return nil, fmt.Errorf("parsing tree: %w", err)
	}
	out := map[string]int{}
	var walk func(n *I3Node, ws string)
	walk = func(n *I3Node, ws string) {
		if n.Type == "workspace" {
			ws = n.Name
			out[ws] += 0
		}
		// a container with nothing under it is a window
		if ws != "" && n.Type != "workspace" && len(n.Nodes) == 0 && len(n.FloatingNodes) == 0 {
			out[ws]++
			return
		}
		for i := range n.Nodes {
			walk(&n.Nodes[i], ws)
		}
		for i := range n.FloatingNodes {
			walk(&n.FloatingNodes[i], ws)
		}
	}
	walk(&root, "")
	return out, nil
}

// MoveWorkspaceHere switches to a workspace and moves it to output.
func MoveWorkspaceHere(name, output string) error {
	return RunCommand("workspace " + quoteCriteria(name) + "; move workspace to output " + quoteCriteria(output))
}

// GetFullscreenOutputs reports which outputs currently have a fullscreen window.
func GetFullscreenOutputs() (map[string]bool, error) {
	payload, err := roundTrip(msgTypeGetTree, nil)
	if err != nil {
		return nil, err
	}
	var root I3Node
	if err := json.Unmarshal(payload, &root); err != nil {
		return nil, fmt.Errorf("parsing tree: %w", err)
	}
	return FullscreenOutputs(&root), nil
}

// FullscreenOutputs computes per-output fullscreen state from a GET_TREE root.
func FullscreenOutputs(root *I3Node) map[string]bool {
	res := make(map[string]bool)
	if root == nil {
		return res
	}
	var outs []*I3Node
	collectOutputs(root, &outs)

	global := false
	for _, out := range outs {
		if out.Name == "" || out.Name == "__i3" {
			continue
		}
		res[out.Name] = false
		ws := activeWorkspace(out)
		if ws == nil {
			continue
		}
		switch maxFullscreenMode(ws) {
		case 2:
			global = true
		case 1:
			res[out.Name] = true
		}
	}
	if global {
		for name := range res {
			res[name] = true
		}
	}
	return res
}

func collectOutputs(n *I3Node, outs *[]*I3Node) {
	if n.Type == "output" {
		*outs = append(*outs, n)
		return
	}
	for i := range n.Nodes {
		collectOutputs(&n.Nodes[i], outs)
	}
}

func activeWorkspace(n *I3Node) *I3Node {
	for n != nil && n.Type != "workspace" && len(n.Focus) > 0 {
		n = childByID(n, n.Focus[0])
	}
	if n != nil && n.Type == "workspace" {
		return n
	}
	return nil
}

func maxFullscreenMode(n *I3Node) int {
	best := 0
	// sway sets fullscreen_mode=1 on workspace containers themselves
	if n.Type != "workspace" {
		best = n.FullscreenMode
	}
	if best >= 2 {
		return 2
	}
	for i := range n.Nodes {
		if m := maxFullscreenMode(&n.Nodes[i]); m > best {
			best = m
			if best >= 2 {
				return 2
			}
		}
	}
	for i := range n.FloatingNodes {
		if m := maxFullscreenMode(&n.FloatingNodes[i]); m > best {
			best = m
			if best >= 2 {
				return 2
			}
		}
	}
	return best
}

func findOutput(n *I3Node, name string) *I3Node {
	if n.Type == "output" && n.Name == name {
		return n
	}
	for i := range n.Nodes {
		if found := findOutput(&n.Nodes[i], name); found != nil {
			return found
		}
	}
	return nil
}

// followFocus walks the focus order down to a leaf.
func followFocus(n *I3Node) *I3Node {
	for len(n.Focus) > 0 {
		next := childByID(n, n.Focus[0])
		if next == nil {
			break
		}
		n = next
	}
	return n
}

func childByID(n *I3Node, id int) *I3Node {
	for i := range n.Nodes {
		if n.Nodes[i].ID == id {
			return &n.Nodes[i]
		}
	}
	for i := range n.FloatingNodes {
		if n.FloatingNodes[i].ID == id {
			return &n.FloatingNodes[i]
		}
	}
	return nil
}
