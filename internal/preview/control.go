package preview

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"time"
)

const ControlEnv = "PAWBAR_PREVIEW_CTL"

type ControlReq struct {
	Op     string `json:"op"`
	Module string `json:"module,omitempty"`
	Region string `json:"region,omitempty"`
	Ms     int    `json:"ms,omitempty"`
}

type ControlResp struct {
	OK           bool   `json:"ok"`
	Error        string `json:"error,omitempty"`
	Width        int    `json:"width,omitempty"`
	Height       int    `json:"height,omitempty"`
	Cols         int    `json:"cols,omitempty"`
	Rows         int    `json:"rows,omitempty"`
	Edge         string `json:"edge,omitempty"`
	MarginTop    int    `json:"margin_top,omitempty"`
	MarginBottom int    `json:"margin_bottom,omitempty"`
}

type ControlCall struct {
	Req   ControlReq
	Reply chan ControlResp
}

// listens on a unix socket and funnels preview commands into the panel's main loop.
type ControlServer struct {
	ln   net.Listener
	path string
	ch   chan ControlCall
	done chan struct{}
}

func ListenControl(path string) (*ControlServer, error) {
	if path == "" {
		return nil, nil
	}
	_ = os.Remove(path)
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	s := &ControlServer{
		ln:   ln,
		path: path,
		ch:   make(chan ControlCall, 8),
		done: make(chan struct{}),
	}
	go s.serve()
	return s, nil
}

func (s *ControlServer) Calls() <-chan ControlCall {
	if s == nil {
		return nil
	}
	return s.ch
}

func (s *ControlServer) Close() {
	if s == nil {
		return
	}
	close(s.done)
	_ = s.ln.Close()
	_ = os.Remove(s.path)
}

func (s *ControlServer) serve() {
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			return
		}
		go s.handleConn(conn)
	}
}

func (s *ControlServer) handleConn(conn net.Conn) {
	defer conn.Close()
	sc := bufio.NewScanner(conn)
	enc := json.NewEncoder(conn)
	for sc.Scan() {
		var req ControlReq
		if err := json.Unmarshal(sc.Bytes(), &req); err != nil {
			_ = enc.Encode(ControlResp{Error: err.Error()})
			continue
		}
		reply := make(chan ControlResp, 1)
		select {
		case s.ch <- ControlCall{Req: req, Reply: reply}:
		case <-s.done:
			return
		}
		select {
		case resp := <-reply:
			_ = enc.Encode(resp)
		case <-s.done:
			return
		}
	}
}

type ControlClient struct {
	conn net.Conn
	sc   *bufio.Scanner
	enc  *json.Encoder
}

func DialControl(path string, timeout time.Duration) (*ControlClient, error) {
	deadline := time.Now().Add(timeout)
	for {
		conn, err := net.DialTimeout("unix", path, time.Second)
		if err == nil {
			return &ControlClient{
				conn: conn,
				sc:   bufio.NewScanner(conn),
				enc:  json.NewEncoder(conn),
			}, nil
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("preview control socket %s: %w", path, err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func (c *ControlClient) Do(req ControlReq) (ControlResp, error) {
	_ = c.conn.SetDeadline(time.Now().Add(10 * time.Second))
	if err := c.enc.Encode(req); err != nil {
		return ControlResp{}, err
	}
	if !c.sc.Scan() {
		if err := c.sc.Err(); err != nil {
			return ControlResp{}, err
		}
		return ControlResp{}, fmt.Errorf("preview control closed")
	}
	var resp ControlResp
	if err := json.Unmarshal(c.sc.Bytes(), &resp); err != nil {
		return ControlResp{}, err
	}
	if !resp.OK {
		return resp, fmt.Errorf("preview control %s: %s", req.Op, resp.Error)
	}
	return resp, nil
}

func (c *ControlClient) Close() {
	if c != nil && c.conn != nil {
		_ = c.conn.Close()
	}
}
