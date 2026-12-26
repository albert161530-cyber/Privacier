package main

import (
	"bufio"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const controlAddress = "127.0.0.1:9051"

func verifyTor(config string) error {
	executable := path("components", "tor", "tor.exe")
	output, err := os.OpenFile(path("logs", "tor-verify.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer output.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := hidden(exec.CommandContext(ctx, executable, "--verify-config", "-f", config))
	cmd.Dir = filepath.Dir(executable)
	cmd.Stdout, cmd.Stderr = output, output
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("Tor rejected torrc or could not start. See tor-verify.log: %w", err)
	}
	return nil
}

// Only simple replies are needed for AUTHENTICATE and GETINFO status/bootstrap-phase.
// Never include the cookie, outgoing command or raw control reply in logs.
func reply(reader *bufio.Reader) (string, error) {
	var result strings.Builder
	for i := 0; i < 32; i++ {
		line, err := reader.ReadString('\n')
		if err != nil {
			return "", err
		}
		if len(line) < 6 || line[:3] != "250" || !strings.HasSuffix(line, "\r\n") {
			return "", errors.New("unexpected Tor control response")
		}
		result.WriteString(line[4:len(line)-2] + "\n")
		switch line[3] {
		case ' ':
			return result.String(), nil
		case '-':
			continue
		default:
			return "", errors.New("invalid control response separator")
		}
	}
	return "", errors.New("Tor control response exceeds limit")
}

var progressPattern = regexp.MustCompile(`\bPROGRESS=([0-9]{1,3})\b`)

// SAFECOOKIE proves that the local server knows the cookie before we authenticate.
func cookieProof(direction string, cookie, client, server []byte) []byte {
	mac := hmac.New(sha256.New, []byte("Tor safe cookie authentication "+direction+" hash"))
	mac.Write(cookie)
	mac.Write(client)
	mac.Write(server)
	return mac.Sum(nil)
}

func authenticateController(conn io.ReadWriter, cookie []byte) (*bufio.Reader, error) {
	if len(cookie) != 32 {
		return nil, errors.New("invalid control cookie length")
	}
	reader := bufio.NewReader(io.LimitReader(conn, 65536))
	nonce := make([]byte, 32)
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	if _, err := fmt.Fprintf(conn, "AUTHCHALLENGE SAFECOOKIE %x\r\n", nonce); err != nil {
		return nil, err
	}
	challenge, err := reply(reader)
	if err != nil {
		return nil, err
	}
	fields := strings.Fields(challenge)
	if len(fields) != 3 || fields[0] != "AUTHCHALLENGE" {
		return nil, errors.New("invalid control challenge")
	}
	proof, e1 := hex.DecodeString(strings.TrimPrefix(fields[1], "SERVERHASH="))
	server, e2 := hex.DecodeString(strings.TrimPrefix(fields[2], "SERVERNONCE="))
	if e1 != nil || e2 != nil || len(server) != 32 || !hmac.Equal(proof, cookieProof("server-to-controller", cookie, nonce, server)) {
		return nil, errors.New("invalid Tor server proof")
	}
	answer := cookieProof("controller-to-server", cookie, nonce, server)
	if _, err := fmt.Fprintf(conn, "AUTHENTICATE %x\r\n", answer); err != nil {
		return nil, err
	}
	if _, err := reply(reader); err != nil {
		return nil, err
	}
	return reader, nil
}

func progress(conn io.ReadWriter, cookie []byte) (int, error) {
	reader, err := authenticateController(conn, cookie)
	if err != nil {
		return 0, err
	}
	if _, err := io.WriteString(conn, "GETINFO status/bootstrap-phase\r\n"); err != nil {
		return 0, err
	}
	text, err := reply(reader)
	if err != nil {
		return 0, err
	}
	match := progressPattern.FindStringSubmatch(text)
	if match == nil {
		return 0, errors.New("missing bootstrap percentage")
	}
	value, err := strconv.Atoi(match[1])
	if err != nil || value > 100 {
		return 0, errors.New("invalid bootstrap percentage")
	}
	return value, nil
}

func controlProgress() (int, error) {
	return controlProgressAt(controlAddress, path("tor-data", "control_auth_cookie"))
}

func controlProgressAt(address, cookiePath string) (int, error) {
	cookie, err := os.ReadFile(cookiePath)
	if err != nil {
		return 0, err
	}
	conn, err := net.DialTimeout("tcp4", address, 2*time.Second)
	if err != nil {
		return 0, err
	}
	defer conn.Close()
	if err = conn.SetDeadline(time.Now().Add(4 * time.Second)); err != nil {
		return 0, err
	}
	return progress(conn, cookie)
}

func waitBootstrap(pid int) error {
	return waitBootstrapAt(pid, controlAddress, path("tor-data", "control_auth_cookie"))
}

func waitBootstrapAt(pid int, address, cookiePath string) error {
	return waitBootstrapContext(context.Background(),pid,address,cookiePath)
}
func waitBootstrapContext(ctx context.Context,pid int,address,cookiePath string) error {
	deadline := time.Now().Add(4 * time.Minute)
	last := -1
	checkProcess := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if ctx.Err()!=nil{return ctx.Err()}
		if isLatched() {
			return errors.New("Emergency stop")
		}
		value, err := controlProgressAt(address, cookiePath)
		if err == nil && value != last {
			last = value
			emit("starting_tor", fmt.Sprintf("%d%%", value))
			if value == 100 {
				return nil
			}
		}
		if time.Now().After(checkProcess) {
			if _, e := ps("running", []int{pid}); e != nil {
				return errors.New("Tor exited during bootstrap. See tor.log")
			}
			if err != nil {
				log.Printf("Waiting for Tor control port: %v", err)
			}
			checkProcess = time.Now().Add(10 * time.Second)
		}
		time.Sleep(time.Second)
	}
	if last < 0 {
		return errors.New("Tor control port did not report progress")
	}
	return fmt.Errorf("Tor bootstrap timed out at %d%%", last)
}
