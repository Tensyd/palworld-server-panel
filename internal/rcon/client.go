// Package rcon implements Palworld's Source RCON variant.
package rcon

import (
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"strings"
	"time"
)

const maxPacket = 4 << 20

type Client struct {
	Address  string
	Password string
	Timeout  time.Duration
}

type Result struct {
	Success      bool   `json:"success"`
	Acknowledged bool   `json:"acknowledged"`
	Response     string `json:"response"`
	Message      string `json:"message"`
}

func send(conn net.Conn, id, kind uint32, body string) error {
	if len(body) > maxPacket-10 || strings.IndexByte(body, 0) >= 0 {
		return errors.New("invalid RCON packet body")
	}
	packet := make([]byte, len(body)+14)
	binary.LittleEndian.PutUint32(packet, uint32(len(packet)-4))
	binary.LittleEndian.PutUint32(packet[4:], id)
	binary.LittleEndian.PutUint32(packet[8:], kind)
	copy(packet[12:], body)
	_, err := conn.Write(packet)
	return err
}

type packet struct {
	id, kind int32
	text     string
}

func receive(conn net.Conn) (packet, error) {
	var header [4]byte
	n, err := io.ReadFull(conn, header[:])
	if err != nil {
		if n != 0 {
			return packet{}, errors.New("incomplete response header")
		}
		return packet{}, err
	}
	length := binary.LittleEndian.Uint32(header[:])
	if length < 10 || length > maxPacket {
		return packet{}, errors.New("invalid response packet size")
	}
	body := make([]byte, length)
	if _, err := io.ReadFull(conn, body); err != nil {
		return packet{}, errors.New("incomplete response packet or response timed out")
	}
	if body[length-2] != 0 || body[length-1] != 0 {
		return packet{}, errors.New("invalid response packet terminator")
	}
	return packet{int32(binary.LittleEndian.Uint32(body)), int32(binary.LittleEndian.Uint32(body[4:])), strings.TrimSpace(string(body[8 : length-2]))}, nil
}

// A single deadline covers the dial, auth, and all partial reads. Palworld
// sometimes sends id=0, and doesn't acknowledge an end-of-response sentinel.
func (c Client) Run(command string, allowSilence bool) Result {
	if c.Password == "" {
		return Result{Message: "RCON_PASSWORD is not configured"}
	}
	deadline := time.Now().Add(c.Timeout)
	conn, err := net.DialTimeout("tcp", c.Address, c.Timeout)
	if err != nil {
		return Result{Message: err.Error()}
	}
	defer conn.Close()
	if err := conn.SetDeadline(deadline); err != nil {
		return Result{Message: err.Error()}
	}
	if err := send(conn, 1, 3, c.Password); err != nil {
		return Result{Message: err.Error()}
	}
	auth, err := receive(conn)
	if err != nil {
		return Result{Message: err.Error()}
	}
	if auth.id == -1 {
		return Result{Message: "Auth failed"}
	}
	if auth.id != 1 || auth.kind != 2 {
		return Result{Message: "unexpected authentication response"}
	}
	if err := send(conn, 2, 2, command); err != nil {
		return Result{Message: err.Error()}
	}
	result := Result{}
	var output strings.Builder
	for {
		reply, err := receive(conn)
		if errors.Is(err, os.ErrDeadlineExceeded) || (errors.Is(err, io.EOF) && result.Acknowledged) {
			break
		}
		if err != nil {
			return Result{Message: err.Error()}
		}
		if reply.id != 0 && reply.id != 2 {
			return Result{Message: "unexpected command response packet"}
		}
		result.Acknowledged = true
		if reply.text != "" {
			if output.Len() > 0 {
				output.WriteByte('\n')
			}
			if output.Len()+len(reply.text) > 4*maxPacket {
				return Result{Message: "RCON response is too large"}
			}
			output.WriteString(reply.text)
		}
		idle := time.Now().Add(1500 * time.Millisecond)
		if idle.Before(deadline) {
			conn.SetReadDeadline(idle)
		}
	}
	result.Success = result.Acknowledged || allowSilence
	result.Response = output.String()
	switch {
	case !result.Success:
		result.Message = "The server did not acknowledge the command"
	case !result.Acknowledged:
		result.Message = "Command sent; this Palworld command did not return an RCON response"
	case result.Response == "":
		result.Message = "Command acknowledged; the server returned no text"
	}
	return result
}
