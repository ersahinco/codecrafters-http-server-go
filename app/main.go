package main

import (
	"bufio"
	"flag"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
)

func handleConnection(conn net.Conn, baseDir string) {
	defer conn.Close()

	reader := bufio.NewReader(conn)

	// 1) Read request line: "GET /path HTTP/1.1"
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

	// 2) Read headers (capture User-Agent for previous stage)
	var userAgent string
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			break // end of headers
		}
		if strings.HasPrefix(strings.ToLower(line), "user-agent:") {
			userAgent = strings.TrimSpace(strings.TrimPrefix(line, "User-Agent:"))
		}
	}

	// 3) Route
	switch {
	case method == "GET" && path == "/":
		writeString(conn, "HTTP/1.1 200 OK\r\n\r\n")

	case method == "GET" && strings.HasPrefix(path, "/echo/"):
		body := strings.TrimPrefix(path, "/echo/")
		writeString(conn, fmt.Sprintf(
			"HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nContent-Length: %d\r\n\r\n%s",
			len(body), body,
		))

	case method == "GET" && path == "/user-agent":
		body := userAgent
		writeString(conn, fmt.Sprintf(
			"HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nContent-Length: %d\r\n\r\n%s",
			len(body), body,
		))

	case method == "GET" && strings.HasPrefix(path, "/files/"):
		filename := strings.TrimPrefix(path, "/files/")

		// Basic traversal guard; keep it simple for the challenge
		if strings.Contains(filename, "..") {
			writeString(conn, "HTTP/1.1 404 Not Found\r\n\r\n")
			return
		}

		absPath := filepath.Join(baseDir, filename)
		data, err := os.ReadFile(absPath)
		if err != nil {
			writeString(conn, "HTTP/1.1 404 Not Found\r\n\r\n")
			return
		}
		// Return raw bytes with proper headers
		header := fmt.Sprintf(
			"HTTP/1.1 200 OK\r\nContent-Type: application/octet-stream\r\nContent-Length: %d\r\n\r\n",
			len(data),
		)
		if _, err := conn.Write([]byte(header)); err == nil {
			_, _ = conn.Write(data)
		}

	default:
		writeString(conn, "HTTP/1.1 404 Not Found\r\n\r\n")
	}
}

func writeString(conn net.Conn, s string) {
	_, _ = conn.Write([]byte(s))
}

func main() {
	// Parse --directory flag
	dirFlag := flag.String("directory", "", "directory to serve files from (absolute path)")
	flag.Parse()

	l, err := net.Listen("tcp", "0.0.0.0:4221")
	if err != nil {
		fmt.Println("Failed to bind to port 4221:", err)
		os.Exit(1)
	}
	defer l.Close()
	fmt.Println("Server listening on :4221, serving files from:", *dirFlag)

	for {
		conn, err := l.Accept()
		if err != nil {
			continue
		}
		go handleConnection(conn, *dirFlag)
	}
}
