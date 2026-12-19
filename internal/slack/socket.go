package slack

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/url"
	"time"

	"github.com/marein/dev-cockpit/internal/netguard"
	"golang.org/x/net/websocket"
)

// idle is how long a connection may stay silent. A ping goes out at a third
// of it, so a link that still lives always answers in time, and one that died
// without a word is noticed within this.
const idle = 90 * time.Second

const (
	maxFrameBytes = 1 << 20
	writeWait     = 10 * time.Second
)

var errLost = errors.New("The connection to Slack broke off.")

// socket is one Socket Mode connection. The library writes one frame at a
// time, an ack, a ping or the pong to Slack's ping, reads come from one
// goroutine.
type socket struct {
	conn net.Conn
	ws   *websocket.Conn
}

// timed gives every read and every write its own deadline, the pong the
// library writes inside a read included. Only real silence or a stalled
// write ends the connection, never a deadline an earlier write left behind.
type timed struct{ net.Conn }

func (c timed) Read(p []byte) (int, error) {
	_ = c.SetReadDeadline(time.Now().Add(idle))
	return c.Conn.Read(p)
}

func (c timed) Write(p []byte) (int, error) {
	_ = c.SetWriteDeadline(time.Now().Add(writeWait))
	return c.Conn.Write(p)
}

var pingCodec = websocket.Codec{Marshal: func(any) ([]byte, byte, error) {
	return []byte("ping"), websocket.PingFrame, nil
}}

// dialSocket opens the address apps.connections.open handed out. It is an
// answer from outside, so it has to be wss, plain ws only where the API root
// is plain http too, a fake of Slack. Nothing of the address reaches an
// error: it carries a ticket that opens the connection.
func dialSocket(ctx context.Context, address string, plain bool) (*socket, error) {
	u, err := url.Parse(address)
	if err != nil || u.Host == "" || !(u.Scheme == "wss" || (plain && u.Scheme == "ws")) {
		return nil, &apiError{code: "a connection address the cockpit does not open"}
	}
	host := u.Host
	if u.Port() == "" {
		host = net.JoinHostPort(u.Hostname(), map[string]string{"wss": "443", "ws": "80"}[u.Scheme])
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	raw, err := (&net.Dialer{Control: netguard.RefuseLinkLocal}).DialContext(ctx, "tcp", host)
	if err != nil {
		return nil, errUnreachable
	}
	conn := raw
	if u.Scheme == "wss" {
		secure := tls.Client(raw, &tls.Config{ServerName: u.Hostname(), MinVersion: tls.VersionTLS12})
		if err := secure.HandshakeContext(ctx); err != nil {
			raw.Close()
			return nil, errUnreachable
		}
		conn = secure
	}
	config, err := websocket.NewConfig(address, "https://slack.com")
	if err != nil {
		conn.Close()
		return nil, errUnreachable
	}
	ws, err := websocket.NewClient(config, timed{conn})
	if err != nil {
		conn.Close()
		return nil, errUnreachable
	}
	ws.MaxPayloadBytes = maxFrameBytes
	return &socket{conn: conn, ws: ws}, nil
}

func (s *socket) read() ([]byte, error) {
	var data []byte
	err := websocket.Message.Receive(s.ws, &data)
	return data, err
}

func (s *socket) send(data []byte) error {
	return websocket.Message.Send(s.ws, string(data))
}

func (s *socket) ping() error {
	return pingCodec.Send(s.ws, nil)
}

func (s *socket) close() { s.conn.Close() }
