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
	if encHeader == "" { return false }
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
	zw.Header.ModTime = time.Unix(0, 0) // deterministic small output
	if _, err := zw.Write(src); err != nil { _ = zw.Close(); return nil, err }
	if err := zw.Close(); err != nil { return nil, err }
	return buf.Bytes(), nil
}

func writeBody(conn net.Conn, status, contentType string, body []byte, gzipWanted bool, addConnClose bool) {
	// Build headers
	if gzipWanted && len(body) > 0 {
		if c, err := gzipCompress(body); err == nil {
			if addConnClose {
				fmt.Fprintf(conn, "HTTP/1.1 %s\r\nContent-Type: %s\r\nContent-Encoding: gzip\r\nContent-Length: %d\r\nConnection: close\r\n\r\n",
					status, contentType, len(c))
			} else {
				fmt.Fprintf(conn, "HTTP/1.1 %s\r\nContent-Type: %s\r\nContent-Encoding: gzip\r\nContent-Length: %d\r\n\r\n",
					status, contentType, len(c))
			}
			_, _ = conn.Write(c)
			return
		}
		// fall back to plain if compression fails
	}
	if addConnClose {
		fmt.Fprintf(conn, "HTTP/1.1 %s\r\nContent-Type: %s\r\nContent-Length: %d\r\nConnection: close\r\n\r\n",
			status, contentType, len(body))
	} else {
		fmt.Fprintf(conn, "HTTP/1.1 %s\r\nContent-Type: %s\r\nContent-Length: %d\r\n\r\n",
			status, contentType, len(body))
	}
	_, _ = conn.Write(body)
}

func writeEmpty(conn net.Conn, status string, addConnClose bool) {
	if addConnClose {
		fmt.Fprintf(conn, "HTTP/1.1 %s\r\nContent-Length: 0\r\nConnection: close\r\n\r\n", status)
	} else {
		fmt.Fprintf(conn, "HTTP/1.1 %s\r\nContent-Length: 0\r\n\r\n", status)
	}
}

func handleConnection(conn net.Conn, baseDir string) {
	defer conn.Close()
	reader := bufio.NewReader(conn)

	for {
		// Optional read deadline so dead clients don't hang forever
		_ = conn.SetReadDeadline(time.Now().Add(120 * time.Second))

		// ---- Request line ----
		requestLine, err := reader.ReadString('\n')
		if err != nil {
			// client closed or network issue -> end this connection
			return
		}
		requestLine = strings.TrimSpace(requestLine)
		if requestLine == "" {
			// ignore stray CRLFs between requests
			continue
		}
		parts := strings.Split(requestLine, " ")
		if len(parts) < 3 {
			// malformed, close connection
			writeEmpty(conn, "400 Bad Request", true)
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
				break // end of headers
			}
			if i := strings.Index(line, ":"); i != -1 {
				key := strings.ToLower(strings.TrimSpace(line[:i]))
				val := strings.TrimSpace(line[i+1:])
				headers[key] = val
			}
		}

		// Connection management (HTTP/1.1 default keep-alive)
		reqConnVal := strings.ToLower(headers["connection"])
		wantClose := (reqConnVal == "close")
		gzipWanted := acceptsGzip(headers["accept-encoding"])

		// ---- Body (only for POST with Content-Length) ----
		var reqBody []byte
		if method == "POST" {
			clStr := headers["content-length"]
			if clStr == "" {
				writeEmpty(conn, "411 Length Required", wantClose)
				if wantClose { return }
				continue
			}
			n, err := strconv.Atoi(clStr)
			if err != nil || n < 0 {
				writeEmpty(conn, "400 Bad Request", wantClose)
				if wantClose { return }
				continue
			}
			reqBody = make([]byte, n)
			if _, err := io.ReadFull(reader, reqBody); err != nil {
				writeEmpty(conn, "400 Bad Request", wantClose)
				if wantClose { return }
				continue
			}
		}

		// ---- Routing ----
		switch {
		// POST /files/{filename}
		case method == "POST" && strings.HasPrefix(path, "/files/"):
			filename := strings.TrimPrefix(path, "/files/")
			if filename == "" || strings.Contains(filename, "..") {
				writeEmpty(conn, "404 Not Found", wantClose)
				if wantClose { return }
				continue
			}
			baseAbs, _ := filepath.Abs(baseDir)
			targetAbs, _ := filepath.Abs(filepath.Join(baseDir, filename))
			if !strings.HasPrefix(targetAbs, baseAbs+string(os.PathSeparator)) && targetAbs != baseAbs {
				writeEmpty(conn, "404 Not Found", wantClose)
				if wantClose { return }
				continue
			}
			if err := os.WriteFile(targetAbs, reqBody, 0644); err != nil {
				writeEmpty(conn, "500 Internal Server Error", wantClose)
				if wantClose { return }
				continue
			}
			writeEmpty(conn, "201 Created", wantClose)

		// GET /files/{filename}
		case method == "GET" && strings.HasPrefix(path, "/files/"):
			filename := strings.TrimPrefix(path, "/files/")
			if filename == "" || strings.Contains(filename, "..") {
				writeEmpty(conn, "404 Not Found", wantClose)
				if wantClose { return }
				continue
			}
			baseAbs, _ := filepath.Abs(baseDir)
			targetAbs, _ := filepath.Abs(filepath.Join(baseDir, filename))
			if !strings.HasPrefix(targetAbs, baseAbs+string(os.PathSeparator)) && targetAbs != baseAbs {
				writeEmpty(conn, "404 Not Found", wantClose)
				if wantClose { return }
				continue
			}
			data, err := os.ReadFile(targetAbs)
			if err != nil {
				writeEmpty(conn, "404 Not Found", wantClose)
			} else {
				// (not gzipping files in this stage)
				writeBody(conn, "200 OK", "application/octet-stream", data, false, wantClose)
			}

		// GET /echo/{str}  (gzip if requested)
		case method == "GET" && strings.HasPrefix(path, "/echo/"):
			body := []byte(strings.TrimPrefix(path, "/echo/"))
			writeBody(conn, "200 OK", "text/plain", body, gzipWanted, wantClose)

		// GET /user-agent  (gzip if requested)
		case method == "GET" && path == "/user-agent":
			ua := []byte(headers["user-agent"])
			writeBody(conn, "200 OK", "text/plain", ua, gzipWanted, wantClose)

		// GET /
		case method == "GET" && path == "/":
			writeEmpty(conn, "200 OK", wantClose)

		default:
			writeEmpty(conn, "404 Not Found", wantClose)
		}

		// If client asked to close, end the loop after responding
		if wantClose {
			return
		}
		// otherwise: loop back to read the next request on the SAME connection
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
		go handleConnection(conn, *dirFlag) // concurrent per-connection handler
	}
}
