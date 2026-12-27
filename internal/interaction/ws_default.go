// Copyright © 2023 OpenIM SDK. All rights reserved.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

//go:build !js

package interaction

import (
	"crypto/tls"
	"net/http"
	"time"

	"github.com/gorilla/websocket"
)

type Default struct {
	ConnType  int
	conn      *websocket.Conn
	isSetConf bool
	tlsConfig *tls.Config
}

// SetTLSConfig installs an optional TLS configuration used for wss dials.
// A nil config keeps the default system root pool and hostname verification.
func (d *Default) SetTLSConfig(cfg *tls.Config) {
	if cfg == nil {
		d.tlsConfig = nil
		return
	}
	d.tlsConfig = cfg.Clone()
}

func (d *Default) SetReadDeadline(timeout time.Duration) error {
	return d.conn.SetReadDeadline(time.Now().Add(timeout))
}

func (d *Default) SetWriteDeadline(timeout time.Duration) error {
	return d.conn.SetWriteDeadline(time.Now().Add(timeout))
}

func (d *Default) SetReadLimit(limit int64) {
	d.conn.SetReadLimit(limit)

}

func (d *Default) SetPingHandler(handler PingPongHandler) {
	d.conn.SetPingHandler(handler)
}

func (d *Default) SetPongHandler(handler PingPongHandler) {
	d.conn.SetPongHandler(handler)
}

func (d *Default) LocalAddr() string {
	return d.conn.LocalAddr().String()
}

func NewWebSocket(connType int) *Default {
	return &Default{ConnType: connType}
}
func (d *Default) Close() error {
	if d.conn == nil {
		return nil
	}
	return d.conn.Close()
}

func (d *Default) WriteMessage(messageType int, message []byte) error {
	return d.conn.WriteMessage(messageType, message)
}

func (d *Default) ReadMessage() (int, []byte, error) {
	return d.conn.ReadMessage()
}

func (d *Default) Dial(urlStr string, requestHeader http.Header) (*http.Response, error) {
	dialer := *websocket.DefaultDialer
	if dialer.HandshakeTimeout <= 0 || dialer.HandshakeTimeout > 10*time.Second {
		dialer.HandshakeTimeout = 10 * time.Second
	}
	if d.tlsConfig != nil {
		dialer.TLSClientConfig = d.tlsConfig.Clone()
	}
	conn, httpResp, err := dialer.Dial(urlStr, requestHeader)
	if err == nil {
		d.conn = conn
	}
	return httpResp, err

}

func (d *Default) IsNil() bool {
	if d.conn != nil {
		return false
	}
	return true
}
