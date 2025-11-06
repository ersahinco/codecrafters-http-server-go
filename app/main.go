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
		// parse "Key: Value"
		if i := strings.Index(line, ":"); i != -1 {
			key := strings.ToLower(strings.TrimSpace(line[:i]))
			val := strings.TrimSpace(line[i+1:])
			headers[key] = val
		}
	}

	// Helper to write a plain string response
	write := func(s string) { _, _ = conn.Write([]byte(s)) }

	// ---- Routing ----
	switch {
	// POST /files/{filename}  -> create file with body
	case method == "POST" && strings.HasPrefix(path, "/files/"):
		filename := strings.TrimPrefix(path, "/files/")

		// very basic traversal guard
		if strings.Contains(filename, "..") || filename == "" {
			write("HTTP/1.1 404 Not Found\r\n\r\n")
			return
		}

		clStr, ok := headers["content-length"]
		if !ok {
			// For the challenge, requests include Content-Length; respond 411 if missing (optional)
			write("HTTP/1.1 411 Length Required\r\n\r\n")
			return
		}
		n, err := strconv.Atoi(clStr)
		if err != nil || n < 0 {
			write("HTTP/1.1 400 Bad Request\r\n\r\n")
			return
		}

		// Read exactly n bytes from body
		body := make([]byte, n)
		if _, err := io.ReadFull(reader, body); err != nil {
			write("HTTP/1.1 400 Bad Request\r\n\r\n")
			return
		}

		// Ensure write stays under baseDir
		baseAbs, _ := filepath.Abs(baseDir)
		targetAbs, _ := filepath.Abs(filepath.Join(baseDir, filename))
		// Must be inside baseAbs/
		if !strings.HasPrefix(targetAbs, baseAbs+string(os.PathSeparator)) && targetAbs != baseAbs {
			write("HTTP/1.1 404 Not Found\r\n\r\n")
			return
		}

		if err := os.WriteFile(targetAbs, body, 0644); err != nil {
			// For the challenge, 500 is fine on unexpected fs errors
			write("HTTP/1.1 500 Internal Server Error\r\n\r\n")
			return
		}

		write("HTTP/1.1 201 Created\r\n\r\n")
		return

	// GET /files/{filename}  -> serve file as octet-stream
	case method == "GET" && strings.HasPrefix(path, "/files/"):
		filename := strings.TrimPrefix(path, "/files/")
		if strings.Contains(filename, "..") || filename == "" {
			write("HTTP/1.1 404 Not Found\r\n\r\n")
			return
		}

		baseAbs, _ := filepath.Abs(baseDir)
		targetAbs, _ := filepath.Abs(filepath.Join(baseDir, filename))
		if !strings.HasPrefix(targetAbs, baseAbs+string(os.PathSeparator)) && targetAbs != baseAbs {
			write("HTTP/1.1 404 Not Found\r\n\r\n")
			return
		}

		data, err := os.ReadFile(targetAbs)
		if err != nil {
			write("HTTP/1.1 404 Not Found\r\n\r\n")
			return
		}
		header := fmt.Sprintf(
			"HTTP/1.1 200 OK\r\nContent-Type: application/octet-stream\r\nContent-Length: %d\r\n\r\n",
			len(data),
		)
		if _, err := conn.Write([]byte(header)); err == nil {
			_, _ = conn.Write(data)
		}
		return

	// keep earlier stages working
	case method == "GET" && strings.HasPrefix(path, "/echo/"):
		body := strings.TrimPrefix(path, "/echo/")
		write(fmt.Sprintf("HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nContent-Length: %d\r\n\r\n%s", len(body), body))
		return

	case method == "GET" && path == "/user-agent":
		ua := headers["user-agent"]
		write(fmt.Sprintf("HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nContent-Length: %d\r\n\r\n%s", len(ua), ua))
		return

	case method == "GET" && path == "/":
		write("HTTP/1.1 200 OK\r\n\r\n")
		return

	default:
		write("HTTP/1.1 404 Not Found\r\n\r\n")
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
