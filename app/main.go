package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func acceptsGzip(encHeader string) bool {
	if encHeader == "" {
		return false
	}
	for _, part := range strings.Split(encHeader, ",") {
		token := strings.ToLower(strings.TrimSpace(strings.SplitN(part, ";", 2)[0]))
		if token == "gzip" {
			return true
		}
	}
	return false
}

func gzipCompress(src []byte) ([]byte, error) {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	// Optional: make output deterministic for tiny tests
	zw.Header.ModTime = time.Unix(0, 0)
	if _, err := zw.Write(src); err != nil {
		_ = zw.Close()
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// writeBody writes a 200 OK (or other status) with optional gzip.
func writeBody(conn net.Conn, status, contentType string, body []byte, gzipWanted bool) {
	if gzipWanted && len(body) > 0 {
		c, err := gzipCompress(body)
		if err == nil {
			fmt.Fprintf(conn, "HTTP/1.1 %s\r\nContent-Type: %s\r\nContent-Encoding: gzip\r\nContent-Length: %d\r\n\r\n",
				status, contentType, len(c))
			_, _ = conn.Write(c)
			return
		}
		// If compression fails, fall back to plain
	}
	fmt.Fprintf(conn, "HTTP/1.1 %s\r\nContent-Type: %s\r\nContent-Length: %d\r\n\r\n",
		status, contentType, len(body))
	_, _ = conn.Write(body)
}

func writeString(conn net.Conn, s string) { _, _ = conn.Write([]byte(s)) }

func handleConnection(conn net.Conn, baseDir string) {
	defer conn.Close()

	reader := bufio.NewReader(conn)

	// ---- Request line ----
	requestLine, err := reader.ReadString('\n')
	if err != nil {
		return
	}
	requestLine = strings.TrimSpace(requestLine)
	parts := strings.Split(requestLine, " ")
	if len(parts) < 3 {
		return
	}
	method, path := parts[0], parts[1]

	// ---- Headers ----
	headers := make(map[string]string)
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			break
		}
		if i := strings.Index(line, ":"); i != -1 {
			key := strings.ToLower(strings.TrimSpace(line[:i]))
			val := strings.TrimSpace(line[i+1:])
			headers[key] = val
		}
	}
	gzipWanted := acceptsGzip(headers["accept-encoding"])

	// ---- Routing ----
	switch {
	// POST /files/{filename} -> create file with body
	case method == "POST" && strings.HasPrefix(path, "/files/"):
		filename := strings.TrimPrefix(path, "/files/")
		if strings.Contains(filename, "..") || filename == "" {
			writeString(conn, "HTTP/1.1 404 Not Found\r\n\r\n")
			return
		}

		clStr, ok := headers["content-length"]
		if !ok {
			writeString(conn, "HTTP/1.1 411 Length Required\r\n\r\n")
			return
		}
		n, err := strconv.Atoi(clStr)
		if err != nil || n < 0 {
			writeString(conn, "HTTP/1.1 400 Bad Request\r\n\r\n")
			return
		}

		body := make([]byte, n)
		if _, err := io.ReadFull(reader, body); err != nil {
			writeString(conn, "HTTP/1.1 400 Bad Request\r\n\r\n")
			return
		}

		baseAbs, _ := filepath.Abs(baseDir)
		targetAbs, _ := filepath.Abs(filepath.Join(baseDir, filename))
		if !strings.HasPrefix(targetAbs, baseAbs+string(os.PathSeparator)) && targetAbs != baseAbs {
			writeString(conn, "HTTP/1.1 404 Not Found\r\n\r\n")
			return
		}

		if err := os.WriteFile(targetAbs, body, 0644); err != nil {
			writeString(conn, "HTTP/1.1 500 Internal Server Error\r\n\r\n")
			return
		}

		// No body for 201
		writeString(conn, "HTTP/1.1 201 Created\r\n\r\n")
		return

	// GET /files/{filename} -> serve file (we keep it uncompressed for now; tests only require /echo)
	case method == "GET" && strings.HasPrefix(path, "/files/"):
		filename := strings.TrimPrefix(path, "/files/")
		if strings.Contains(filename, "..") || filename == "" {
			writeString(conn, "HTTP/1.1 404 Not Found\r\n\r\n")
			return
		}
		baseAbs, _ := filepath.Abs(baseDir)
		targetAbs, _ := filepath.Abs(filepath.Join(baseDir, filename))
		if !strings.HasPrefix(targetAbs, baseAbs+string(os.PathSeparator)) && targetAbs != baseAbs {
			writeString(conn, "HTTP/1.1 404 Not Found\r\n\r\n")
			return
		}
		data, err := os.ReadFile(targetAbs)
		if err != nil {
			writeString(conn, "HTTP/1.1 404 Not Found\r\n\r\n")
			return
		}
		// Not required to gzip files for this stage
		writeBody(conn, "200 OK", "application/octet-stream", data, false)
		return

	// GET /echo/{str} -> gzip if requested (this stage’s test)
	case method == "GET" && strings.HasPrefix(path, "/echo/"):
		body := []byte(strings.TrimPrefix(path, "/echo/"))
		writeBody(conn, "200 OK", "text/plain", body, gzipWanted)
		return

	// GET /user-agent -> you can gzip this too if you like
	case method == "GET" && path == "/user-agent":
		ua := []byte(headers["user-agent"])
		writeBody(conn, "200 OK", "text/plain", ua, gzipWanted)
		return

	// GET / -> no body
	case method == "GET" && path == "/":
		writeString(conn, "HTTP/1.1 200 OK\r\n\r\n")
		return

	default:
		writeString(conn, "HTTP/1.1 404 Not Found\r\n\r\n")
		return
	}
}

func main() {
	dirFlag := flag.String("directory", "", "directory to serve files from (absolute path)")
	flag.Parse()

	l, err := net.Listen("tcp", "0.0.0.0:4221")
	if err != nil {
		fmt.Println("Failed to bind to port 4221:", err)
		os.Exit(1)
	}
	defer l.Close()
	fmt.Println("Server listening on :4221, files dir:", *dirFlag)

	for {
		conn, err := l.Accept()
		if err != nil {
			continue
		}
		go handleConnection(conn, *dirFlag)
	}
}
