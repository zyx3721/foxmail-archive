// Package imapstub is a tiny scripted IMAP server used only by tests.
package imapstub

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"fmt"
	"math/big"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Mail struct {
	UID  uint32
	Raw  []byte
	Date time.Time
}

type Folder struct {
	Name  string
	Raw   string // wire form (modified UTF-7) when different from Name
	Mails []Mail
}

type Server struct {
	User    string
	Pass    string
	Folders []Folder
	// Delay slows each command response; tests set it to keep jobs running long enough to cancel.
	Delay time.Duration

	ln        net.Listener
	mu        sync.Mutex
	conns     map[net.Conn]bool
	active    int
	maxActive int
}

// MaxConcurrency reports the peak number of simultaneous client connections observed.
func (s *Server) MaxConcurrency() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.maxActive
}

func selfSignedCert() (tls.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "foxmail-archive-test"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"localhost"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, err
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, nil
}

// Start launches the stub on an ephemeral 127.0.0.1 port.
func Start(user, pass string, folders []Folder) (*Server, error) {
	cert, err := selfSignedCert()
	if err != nil {
		return nil, err
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}})
	if err != nil {
		return nil, err
	}
	s := &Server{User: user, Pass: pass, Folders: folders, ln: ln, conns: map[net.Conn]bool{}}
	go s.accept()
	return s, nil
}

func (s *Server) Port() int { return s.ln.Addr().(*net.TCPAddr).Port }

func (s *Server) Close() {
	_ = s.ln.Close()
	s.mu.Lock()
	for c := range s.conns {
		_ = c.Close()
	}
	s.mu.Unlock()
}

func (s *Server) accept() {
	for {
		c, err := s.ln.Accept()
		if err != nil {
			return
		}
		s.mu.Lock()
		s.conns[c] = true
		s.mu.Unlock()
		go s.handle(c)
	}
}

func parseQuoted(s string) []string {
	var out []string
	i := 0
	for i < len(s) {
		for i < len(s) && s[i] == ' ' {
			i++
		}
		if i >= len(s) {
			break
		}
		if s[i] == '"' {
			i++
			var sb strings.Builder
			for i < len(s) {
				if s[i] == '\\' && i+1 < len(s) {
					sb.WriteByte(s[i+1])
					i += 2
					continue
				}
				if s[i] == '"' {
					i++
					break
				}
				sb.WriteByte(s[i])
				i++
			}
			out = append(out, sb.String())
			continue
		}
		start := i
		for i < len(s) && s[i] != ' ' {
			i++
		}
		out = append(out, s[start:i])
	}
	return out
}

func wireName(f Folder) string {
	if f.Raw != "" {
		return f.Raw
	}
	return f.Name
}

func (s *Server) findFolder(args []string) *Folder {
	if len(args) < 1 {
		return nil
	}
	name := args[0]
	for i := range s.Folders {
		if strings.EqualFold(s.Folders[i].Name, name) || strings.EqualFold(wireName(s.Folders[i]), name) {
			return &s.Folders[i]
		}
	}
	return nil
}

func (s *Server) handle(conn net.Conn) {
	defer func() {
		_ = conn.Close()
		s.mu.Lock()
		delete(s.conns, conn)
		s.active--
		s.mu.Unlock()
	}()
	s.mu.Lock()
	s.active++
	if s.active > s.maxActive {
		s.maxActive = s.active
	}
	s.mu.Unlock()
	r := bufio.NewReader(conn)
	w := bufio.NewWriter(conn)
	write := func(line string) {
		_, _ = w.WriteString(line + "\r\n")
		_ = w.Flush()
	}
	write("* OK [CAPABILITY IMAP4rev1 AUTH=PLAIN] imapstub ready")
	var selected *Folder
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		parts := strings.SplitN(line, " ", 3)
		if len(parts) < 2 {
			continue
		}
		tag := parts[0]
		cmd := strings.ToUpper(parts[1])
		if s.Delay > 0 && cmd != "LOGOUT" {
			time.Sleep(s.Delay)
		}
		rest := ""
		if len(parts) == 3 {
			rest = parts[2]
		}
		args := parseQuoted(rest)
		switch cmd {
		case "CAPABILITY":
			write("* CAPABILITY IMAP4rev1 AUTH=PLAIN")
			write(tag + " OK CAPABILITY completed")
		case "NOOP":
			write(tag + " OK NOOP completed")
		case "ID":
			write(`* ID ("name" "imapstub")`)
			write(tag + " OK ID completed")
		case "LOGIN":
			if len(args) >= 2 && args[0] == s.User && args[1] == s.Pass {
				write(tag + " OK LOGIN completed")
			} else {
				write(tag + " NO [AUTHENTICATIONFAILED] login failed")
			}
		case "LIST", "LSUB", "XLIST":
			if len(args) >= 2 && (args[1] == "*" || args[1] == "%") && (args[0] == "" || args[0] == `""`) {
				for _, f := range s.Folders {
					hasChild := false
					for _, o := range s.Folders {
						if strings.HasPrefix(o.Name, f.Name+"/") {
							hasChild = true
						}
					}
					flag := `\HasNoChildren`
					if hasChild {
						flag = `\HasChildren`
					}
					write(fmt.Sprintf(`* LIST (%s) "/" "%s"`, flag, strings.ReplaceAll(wireName(f), `"`, `\"`)))
				}
			}
			write(tag + " OK LIST completed")
		case "STATUS":
			if f := s.findFolder(args); f != nil {
				write(fmt.Sprintf(`* STATUS "%s" (MESSAGES %d UIDNEXT %d UIDVALIDITY 1 UNSEEN 0)`, wireName(*f), len(f.Mails), maxUID(f)+1))
				write(tag + " OK STATUS completed")
			} else {
				write(tag + " NO no such folder")
			}
		case "SELECT", "EXAMINE":
			f := s.findFolder(args)
			if f == nil {
				write(tag + " NO [NONEXISTENT] no such folder")
				continue
			}
			selected = f
			write(fmt.Sprintf("* %d EXISTS", len(f.Mails)))
			write("* 0 RECENT")
			write("* OK [UIDVALIDITY 1] ok")
			write("* OK [UIDNEXT " + strconv.Itoa(int(maxUID(f)+1)) + "] ok")
			write(tag + " OK [READ-ONLY] SELECT completed")
		case "SEARCH":
			if selected == nil {
				write(tag + " NO no mailbox")
				continue
			}
			var uids []string
			for _, m := range selected.Mails {
				uids = append(uids, strconv.FormatUint(uint64(m.UID), 10))
			}
			write("* SEARCH " + strings.Join(uids, " "))
			write(tag + " OK SEARCH completed")
		case "UID":
			if len(args) < 1 {
				write(tag + " BAD missing uid subcommand")
				continue
			}
			sub := strings.ToUpper(args[0])
			switch sub {
			case "SEARCH":
				if selected == nil {
					write(tag + " NO no mailbox")
					continue
				}
				var uids []string
				for _, m := range selected.Mails {
					uids = append(uids, strconv.FormatUint(uint64(m.UID), 10))
				}
				write("* SEARCH " + strings.Join(uids, " "))
				write(tag + " OK UID SEARCH completed")
			case "FETCH":
				if selected == nil {
					write(tag + " NO no mailbox")
					continue
				}
				// args: [FETCH, set, "(...)"]
				if len(args) < 3 {
					write(tag + " BAD missing fetch args")
					continue
				}
				set := parseSet(args[1])
				items := strings.ToUpper(strings.Join(args[2:], " "))
				wantRaw := strings.Contains(items, "BODY.PEEK[]") || strings.Contains(items, "BODY[]")
				for i, m := range selected.Mails {
					if !set[m.UID] {
						continue
					}
					if wantRaw {
						_, _ = w.WriteString(fmt.Sprintf("* %d FETCH (UID %d BODY[] {%d}\r\n", i+1, m.UID, len(m.Raw)))
						_, _ = w.Write(m.Raw)
						_, _ = w.WriteString(")\r\n")
						_ = w.Flush()
					} else {
						write(fmt.Sprintf(`* %d FETCH (UID %d RFC822.SIZE %d INTERNALDATE "%s")`, i+1, m.UID, len(m.Raw), m.Date.Format("02-Jan-2006 15:04:05 -0700")))
					}
				}
				write(tag + " OK UID FETCH completed")
			default:
				write(tag + " BAD unsupported uid subcommand")
			}
		case "LOGOUT":
			write("* BYE logging out")
			write(tag + " OK LOGOUT completed")
			return
		default:
			write(tag + " OK " + cmd + " completed")
		}
	}
}

func maxUID(f *Folder) uint32 {
	var m uint32
	for _, x := range f.Mails {
		if x.UID > m {
			m = x.UID
		}
	}
	return m
}

func parseSet(s string) map[uint32]bool {
	out := map[uint32]bool{}
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if i := strings.IndexByte(part, ':'); i >= 0 {
			lo, _ := strconv.Atoi(part[:i])
			hi := 0
			if part[i+1:] == "*" {
				hi = 1000000
			} else {
				hi, _ = strconv.Atoi(part[i+1:])
			}
			for u := lo; u <= hi && u <= 1000000; u++ {
				out[uint32(u)] = true
			}
			continue
		}
		n, err := strconv.Atoi(part)
		if err == nil {
			out[uint32(n)] = true
		}
	}
	return out
}
