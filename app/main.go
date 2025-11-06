package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func acceptsGzip(encHeader string) bool {
	if encHeader == "" {
		return false
	}
	// split on comma, trim spaces, compare case-insensitively, ignore q-values
	for _, part := range strings.Split(encHeader, ",") {
		token := strings.ToLower(strings.TrimSpace(strings.SplitN(part, ";", 2)[0]))
		if token == "gzip" {
			return true
		}
	}
	return false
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
			break // end of headers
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

		// No body here → no Content-Encoding header
		writeString(conn, "HTTP/1.1 201 Created\r\n\r\n")
		return

	// GET /files/{filename} -> serve file (with optional Content-Encoding header)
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

		// NOTE: Not actually compressing yet; just set the header if requested.
		if gzipWanted {
			header := fmt.Sprintf(
				"HTTP/1.1 200 OK\r\nContent-Type: application/octet-stream\r\nContent-Encoding: gzip\r\nContent-Length: %d\r\n\r\n",
				len(data),
			)
			if _, err := conn.Write([]byte(header)); err == nil {
				_, _ = conn.Write(data)
			}
		} else {
			header := fmt.Sprintf(
				"HTTP/1.1 200 OK\r\nContent-Type: application/octet-stream\r\nContent-Length: %d\r\n\r\n",
				len(data),
			)
			if _, err := conn.Write([]byte(header)); err == nil {
				_, _ = conn.Write(data)
			}
		}
		return

	// GET /echo/{str} -> echo text/plain (with optional Content-Encoding)
	case method == "GET" && strings.HasPrefix(path, "/echo/"):
		body := strings.TrimPrefix(path, "/echo/")
		if gzipWanted {
			writeString(conn, fmt.Sprintf(
				"HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nContent-Encoding: gzip\r\nContent-Length: %d\r\n\r\n%s",
				len(body), body,
			))
		} else {
			writeString(conn, fmt.Sprintf(
				"HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nContent-Length: %d\r\n\r\n%s",
				len(body), body,
			))
		}
		return

	// GET /user-agent -> return UA (with optional Content-Encoding)
	case method == "GET" && path == "/user-agent":
		ua := headers["user-agent"]
		if gzipWanted {
			writeString(conn, fmt.Sprintf(
				"HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nContent-Encoding: gzip\r\nContent-Length: %d\r\n\r\n%s",
				len(ua), ua,
			))
		} else {
			writeString(conn, fmt.Sprintf(
				"HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nContent-Length: %d\r\n\r\n%s",
				len(ua), ua,
			))
		}
		return

	// GET / -> no body; no Content-Encoding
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
