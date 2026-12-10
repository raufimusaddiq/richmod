package tearhost

import (
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

func Serve(tests ...TestDef) error {
	if len(os.Getenv("TEAR_CHANNEL_FDS")) > 0 {
		spec := os.Getenv("TEAR_CHANNEL_FDS")
		os.Unsetenv("TEAR_CHANNEL_FDS")
		parts := strings.Split(spec, ",")
		if len(parts) != 2 {
			return fmt.Errorf("TEAR_CHANNEL_FDS must be two numbers")
		}
		rn, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
		wn, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
		if err1 != nil || err2 != nil {
			return fmt.Errorf("TEAR_CHANNEL_FDS must be two numbers")
		}
		rf := os.NewFile(uintptr(rn), "tear-read")
		wf := os.NewFile(uintptr(wn), "tear-write")
		return ServeOn(rf, wf, tests...)
	}
	if addr := os.Getenv("TEAR_CHANNEL_ADDR"); addr != "" {
		os.Unsetenv("TEAR_CHANNEL_ADDR")
		conn, err := net.DialTimeout("tcp", addr, 30*time.Second)
		if err != nil {
			return err
		}
		defer conn.Close()
		return ServeOn(conn, conn, tests...)
	}
	if sock := os.Getenv("TEAR_SOCKET"); sock != "" {
		name := os.Getenv("TEAR_HOST")
		if name == "" {
			name = "main"
		}
		return Dial(sock, name, tests...)
	}
	return ServeOn(os.Stdin, os.Stdout, tests...)
}

func Dial(path, name string, tests ...TestDef) error {
	conn, err := net.DialTimeout("unix", path, 30*time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()
	hello := fmt.Sprintf("{\"v\":4,\"hello\":\"host\",\"name\":%s}\n", mustJSONString(name))
	if _, err := conn.Write([]byte(hello)); err != nil {
		return err
	}
	return ServeOn(conn, conn, tests...)
}

func mustJSONString(s string) string {
	b, _ := marshalString(s)
	return string(b)
}

func marshalString(s string) ([]byte, error) {
	var sb strings.Builder
	sb.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			sb.WriteString(`\"`)
		case '\\':
			sb.WriteString(`\\`)
		case '\n':
			sb.WriteString(`\n`)
		case '\r':
			sb.WriteString(`\r`)
		case '\t':
			sb.WriteString(`\t`)
		default:
			if r < 0x20 {
				sb.WriteString(fmt.Sprintf(`\u%04x`, r))
			} else {
				sb.WriteRune(r)
			}
		}
	}
	sb.WriteByte('"')
	return []byte(sb.String()), nil
}
