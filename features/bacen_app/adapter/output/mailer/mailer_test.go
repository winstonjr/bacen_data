package mailer

import (
	"bufio"
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeSMTP accepts one message and returns what it received.
func fakeSMTP(t *testing.T) (port string, got chan string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })
	got = make(chan string, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		r := bufio.NewReader(c)
		say := func(s string) { _, _ = c.Write([]byte(s + "\r\n")) }
		say("220 fake ESMTP")
		var data strings.Builder
		inData := false
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			if inData {
				if line == ".\r\n" {
					inData = false
					say("250 queued")
					continue
				}
				data.WriteString(line)
				continue
			}
			switch cmd := strings.ToUpper(strings.TrimSpace(line)); {
			case strings.HasPrefix(cmd, "EHLO"):
				say("250-fake")
				say("250 8BITMIME")
			case strings.HasPrefix(cmd, "DATA"):
				inData = true
				say("354 go")
			case strings.HasPrefix(cmd, "QUIT"):
				say("221 bye")
				got <- data.String()
				return
			default:
				say("250 ok")
			}
		}
	}()
	return ln.Addr().(*net.TCPAddr).AddrPort().String()[len("127.0.0.1:"):], got
}

// L14: one message with the subject (encoded), the items and their links.
func TestSendThroughSMTP(t *testing.T) {
	port, got := fakeSMTP(t)
	m := New(Config{Host: "127.0.0.1", Port: port, From: "monitor@example.com", Timeout: 5 * time.Second})
	require.True(t, m.Enabled())
	body := "Olá, Ana.\n\n04/12/2026 · Ato do Presidente nº 1.396\n  https://monitor.example/app/documentos/atosecomunicados/136844\n.linha com ponto\n"
	require.NoError(t, m.Send(context.Background(), "ana@example.com", "[BACEN Monitor] Minha empresa: 1 novidade(s)", body))
	msg := <-got
	assert.Contains(t, msg, "From: monitor@example.com\r\n")
	assert.Contains(t, msg, "To: ana@example.com\r\n")
	assert.Contains(t, msg, "Subject: [BACEN Monitor] Minha empresa: 1 novidade(s)\r\n")
	assert.Contains(t, msg, "Content-Type: text/plain; charset=utf-8")
	assert.Contains(t, msg, "https://monitor.example/app/documentos/atosecomunicados/136844\r\n")
	assert.Contains(t, msg, "\r\n..linha com ponto\r\n", "dot-stuffed once on the wire")
}

func TestDisabledAndHeaderInjection(t *testing.T) {
	assert.False(t, New(Config{}).Enabled())
	assert.Error(t, New(Config{}).Send(context.Background(), "a@b.c", "s", "b"))
	m := New(Config{Host: "127.0.0.1", Port: "1", From: "x@y.z"})
	assert.Error(t, m.Send(context.Background(), "a@b.c\r\nBcc: evil@x.y", "s", "b"))
	assert.Contains(t, string(Message("a@b.c", "d@e.f", "Notificação", "x", time.Unix(0, 0))), "Subject: =?utf-8?q?Notifica=C3=A7=C3=A3o?=")
}
