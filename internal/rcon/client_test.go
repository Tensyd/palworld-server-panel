package rcon

import (
	"encoding/binary"
	"net"
	"strings"
	"testing"
	"time"
)

func server(t *testing.T, serve func(net.Conn)) Client {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(3 * time.Second))
		auth, err := receive(conn)
		if err != nil || auth.id != 1 || auth.kind != 3 || auth.text != "fixture" {
			t.Errorf("auth: %+v %v", auth, err)
			return
		}
		serve(conn)
	}()
	t.Cleanup(func() { listener.Close(); <-done })
	return Client{Address: listener.Addr().String(), Password: "fixture", Timeout: 500 * time.Millisecond}
}

func withCommand(t *testing.T, reply func(net.Conn)) Client {
	return server(t, func(conn net.Conn) {
		if err := send(conn, 1, 2, ""); err != nil {
			t.Error(err)
			return
		}
		cmd, err := receive(conn)
		if err != nil || cmd.id != 2 || cmd.kind != 2 {
			t.Errorf("command: %+v %v", cmd, err)
			return
		}
		reply(conn)
	})
}

func TestRCONResponses(t *testing.T) {
	for _, test := range []struct {
		name    string
		respond func(net.Conn)
		ok      bool
		value   string
	}{
		{"multiple", func(c net.Conn) { send(c, 0, 0, "first"); send(c, 2, 0, "second") }, true, "first\nsecond"},
		{"empty", func(c net.Conn) { send(c, 2, 0, "") }, true, ""},
		{"wrong-id", func(c net.Conn) { send(c, 17, 0, "unexpected") }, false, ""},
		{"bad-size", func(c net.Conn) { binary.Write(c, binary.LittleEndian, uint32(2)) }, false, ""},
		{"partial", func(c net.Conn) { binary.Write(c, binary.LittleEndian, uint32(12)); c.Write([]byte{0}) }, false, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			result := withCommand(t, test.respond).Run("Info", false)
			if result.Success != test.ok || result.Acknowledged != test.ok || result.Response != test.value {
				t.Fatalf("%+v", result)
			}
		})
	}
}

func TestAuthAndTimeout(t *testing.T) {
	client := server(t, func(c net.Conn) { send(c, ^uint32(0), 2, "") })
	if got := client.Run("Save", false); got.Success || got.Message != "Auth failed" {
		t.Fatal(got)
	}
	for _, tolerate := range []bool{true, false} {
		client := withCommand(t, func(c net.Conn) { time.Sleep(200 * time.Millisecond) })
		client.Timeout = 100 * time.Millisecond
		if got := client.Run("ShowPlayers", tolerate); got.Success != tolerate || got.Acknowledged {
			t.Fatal(got)
		}
	}
	slow := withCommand(t, func(c net.Conn) {
		binary.Write(c, binary.LittleEndian, uint32(30))
		for range 30 {
			if _, err := c.Write([]byte{0}); err != nil {
				return
			}
			time.Sleep(30 * time.Millisecond)
		}
	})
	slow.Timeout = 180 * time.Millisecond
	started := time.Now()
	result := slow.Run("Info", true)
	if result.Success || !strings.Contains(result.Message, "timed out") || time.Since(started) > time.Second {
		t.Fatal(result)
	}
}
