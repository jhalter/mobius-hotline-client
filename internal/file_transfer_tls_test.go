package internal

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"io"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// selfSignedTLSConfig returns a server config with a throwaway self-signed
// certificate, as Hotline servers commonly use.
func selfSignedTLSConfig(t *testing.T) *tls.Config {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "hotline.test"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create certificate: %v", err)
	}
	return &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
}

// transferPeerResult is what the fake transfer server saw from the client.
type transferPeerResult struct {
	tls   bool
	magic string
	err   error
}

// serveTransferPeer reads the client's HTXF handshake, unwrapping TLS when the
// client starts with a TLS handshake record, and then runs serve, if given.
func serveTransferPeer(conn net.Conn, tlsConfig *tls.Config, serve func(net.Conn) error) transferPeerResult {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))

	reader := bufio.NewReader(conn)
	first, err := reader.Peek(1)
	if err != nil {
		return transferPeerResult{err: err}
	}
	var result transferPeerResult
	var peer net.Conn = &bufferedConn{Conn: conn, reader: reader}
	if first[0] == 0x16 { // TLS handshake record
		result.tls = true
		tlsConn := tls.Server(peer, tlsConfig)
		if err := tlsConn.Handshake(); err != nil {
			result.err = err
			return result
		}
		peer = tlsConn
	}

	handshake := make([]byte, 16)
	if _, err := io.ReadFull(peer, handshake); err != nil {
		result.err = err
		return result
	}
	result.magic = string(handshake[:4])
	if serve != nil {
		result.err = serve(peer)
	}
	return result
}

type bufferedConn struct {
	net.Conn
	reader *bufio.Reader
}

func (c *bufferedConn) Read(p []byte) (int, error) { return c.reader.Read(p) }

func TestTransfersUseSessionTLS(t *testing.T) {
	dataFork := []byte("payload over TLS")

	tests := []struct {
		name    string
		useTLS  bool
		prepare func(*testing.T, *Model, *ServerSession) tea.Cmd
		serve   func(net.Conn) error
		check   func(*testing.T, *Model, tea.Msg)
	}{
		{
			name:   "TLS download",
			useTLS: true,
			prepare: func(t *testing.T, m *Model, session *ServerSession) tea.Cmd {
				txID := [4]byte{1}
				m.taskManager.Add(&Task{ID: "tls-download", FileName: "file.bin", Status: TaskPending})
				session.pendingDownloads[txID] = "tls-download"
				_, cmd := m.handleDownloadReplyForSession(session, downloadReplyMsg{txID: txID, refNum: [4]byte{9, 9, 9, 9}})
				return cmd
			},
			serve: func(conn net.Conn) error {
				ffoHeader := make([]byte, flattenedFileHeaderSize)
				binary.BigEndian.PutUint16(ffoHeader[22:24], 2)
				if _, err := conn.Write(ffoHeader); err != nil {
					return err
				}
				if err := writeTestFork(conn, "INFO", []byte("metadata")); err != nil {
					return err
				}
				return writeTestFork(conn, "DATA", dataFork)
			},
			check: func(t *testing.T, m *Model, msg tea.Msg) {
				status, ok := msg.(taskStatusMsg)
				if !ok || status.status != TaskCompleted {
					t.Fatalf("download result = %#v, want completed", msg)
				}
				got, err := os.ReadFile(filepath.Join(m.downloadDir, "file.bin"))
				if err != nil || string(got) != string(dataFork) {
					t.Fatalf("downloaded data = %q, %v; want %q", got, err, dataFork)
				}
			},
		},
		{
			name:   "plain download",
			useTLS: false,
			prepare: func(t *testing.T, m *Model, session *ServerSession) tea.Cmd {
				txID := [4]byte{2}
				m.taskManager.Add(&Task{ID: "plain-download", FileName: "file.bin", Status: TaskPending})
				session.pendingDownloads[txID] = "plain-download"
				_, cmd := m.handleDownloadReplyForSession(session, downloadReplyMsg{txID: txID})
				return cmd
			},
		},
		{
			name:   "TLS upload",
			useTLS: true,
			prepare: func(t *testing.T, m *Model, session *ServerSession) tea.Cmd {
				path := filepath.Join(t.TempDir(), "upload.bin")
				if err := os.WriteFile(path, []byte("upload"), 0o600); err != nil {
					t.Fatalf("write upload: %v", err)
				}
				txID := [4]byte{3}
				m.taskManager.Add(&Task{ID: "tls-upload", LocalPath: path, Status: TaskPending})
				session.pendingUploads[txID] = "tls-upload"
				_, cmd := m.handleUploadReplyForSession(session, uploadReplyMsg{txID: txID})
				return cmd
			},
			serve: func(conn net.Conn) error {
				_, err := io.Copy(io.Discard, conn)
				return err
			},
		},
		{
			name:   "TLS folder download",
			useTLS: true,
			prepare: func(t *testing.T, m *Model, session *ServerSession) tea.Cmd {
				txID := [4]byte{4}
				m.taskManager.Add(&Task{ID: "tls-folder-download", FileName: "Folder", Status: TaskPending, IsFolder: true})
				session.pendingDownloads[txID] = "tls-folder-download"
				_, cmd := m.handleFolderDownloadReplyForSession(session, folderDownloadReplyMsg{txID: txID})
				return cmd
			},
		},
		{
			name:   "TLS folder upload",
			useTLS: true,
			prepare: func(t *testing.T, m *Model, session *ServerSession) tea.Cmd {
				txID := [4]byte{5}
				m.taskManager.Add(&Task{ID: "tls-folder-upload", LocalPath: t.TempDir(), Status: TaskPending, IsFolder: true})
				session.pendingUploads[txID] = "tls-folder-upload"
				_, cmd := m.handleUploadReplyForSession(session, uploadReplyMsg{txID: txID})
				return cmd
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			m := newTestModel(t)
			m.downloadDir = t.TempDir()
			session := newTestSession("transfer-" + test.name)
			session.useTLS = test.useTLS
			attachRecordingClient(m, session)

			tlsConfig := selfSignedTLSConfig(t)
			peerResult := make(chan transferPeerResult, 1)
			var dialed string
			m.networkDial = func(_ context.Context, _, address string) (net.Conn, error) {
				dialed = address
				client, server := net.Pipe()
				go func() { peerResult <- serveTransferPeer(server, tlsConfig, test.serve) }()
				return client, nil
			}

			cmd := test.prepare(t, m, session)
			if cmd == nil {
				t.Fatal("reply handler returned no transfer command")
			}
			msg := cmd()

			result := <-peerResult
			if dialed != "server:5501" {
				t.Fatalf("dialed %q, want server:5501", dialed)
			}
			if result.tls != test.useTLS {
				t.Fatalf("transfer used TLS = %v, want %v", result.tls, test.useTLS)
			}
			if result.magic != "HTXF" {
				t.Fatalf("transfer handshake magic = %q (err %v), want HTXF", result.magic, result.err)
			}
			if test.check != nil {
				test.check(t, m, msg)
			}
		})
	}
}
