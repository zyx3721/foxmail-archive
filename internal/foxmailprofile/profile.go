// Package foxmailprofile builds a Foxmail-for-Mac account directory
// (messages.db + Mail/<a>/<b>/<id>.mail + config/key_value.db + .mail_archive.json).
package foxmailprofile

import (
	"archive/zip"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/mail"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"foxmail-archive/internal/mailparse"
)

const MarkerFile = ".mail_archive.json"

type Folder struct {
	Raw     string `json:"raw"`
	Display string `json:"display"`
}

type Box struct {
	ID               int64
	Title            string
	ParentID         int64
	Serial           int
	Capability       int
	Type             int
	Subtype          int
	ServerPath       string
	ParentServerPath string
}

type Builder struct {
	dir         string
	mailbox     string
	db          *sql.DB
	tx          *sql.Tx
	boxes       []Box
	folderHints []Folder
	byRaw       map[string]*Box
	usedIDs     map[int64]bool
	uidByBox    map[int64]int
	written     int
	clsid       string
	ftsMode     string
	resume      bool
}

const schemaFallback = `
CREATE TABLE meta(key LONGVARCHAR NOT NULL UNIQUE PRIMARY KEY, value LONGVARCHAR);
CREATE TABLE boxes(id INTEGER PRIMARY KEY,title LONGVARCHAR DEFAULT '' NOT NULL,parentid INTEGER DEFAULT 0 NOT NULL,serial INTEGER DEFAULT 0 NOT NULL,capability INTEGER DEFAULT 0 NOT NULL,type INTEGER DEFAULT 0 NOT NULL,subtype INTEGER DEFAULT 0 NOT NULL,serverpath LONGVARCHAR DEFAULT '' NOT NULL,syncstatus LONGVARCHAR DEFAULT '' NOT NULL,serverkey LONGVARCHAR DEFAULT '' NOT NULL,parentserverpath LONGVARCHAR DEFAULT '' NOT NULL,serverpath2010 LONGVARCHAR DEFAULT '' NOT NULL,folderexpanded INTEGER DEFAULT 0 NOT NULL,folderimported INTEGER DEFAULT 0 NOT NULL,folderhidden INTEGER DEFAULT 0 NOT NULL);
CREATE TABLE mailinfo(mailid INTEGER PRIMARY KEY,clsid LONGVARCHAR DEFAULT '' NOT NULL,subject LONGVARCHAR DEFAULT '' NOT NULL,sender LONGVARCHAR DEFAULT '' NOT NULL,from_ LONGVARCHAR DEFAULT '' NOT NULL,to_ LONGVARCHAR DEFAULT '' NOT NULL,reply_to LONGVARCHAR DEFAULT '' NOT NULL,transcribe LONGVARCHAR DEFAULT '' NOT NULL,privacy LONGVARCHAR DEFAULT '' NOT NULL,date INTEGER DEFAULT 0 NOT NULL,timezone LONGVARCHAR DEFAULT '' NOT NULL,size INTEGER DEFAULT 0 NOT NULL,attachment INTEGER DEFAULT 0 NOT NULL,alert INTEGER DEFAULT 0 NOT NULL,priority INTEGER DEFAULT 0 NOT NULL,csender LONGVARCHAR DEFAULT '' NOT NULL,readstat INTEGER DEFAULT 0 NOT NULL,deliverstat INTEGER DEFAULT 0 NOT NULL,reference LONGVARCHAR DEFAULT '' NOT NULL,messageid LONGVARCHAR DEFAULT '' NOT NULL,star INTEGER DEFAULT 0 NOT NULL,remark LONGVARCHAR DEFAULT '' NOT NULL,fileexist INTEGER DEFAULT 0 NOT NULL,inline_attch_exist INTEGER DEFAULT 0 NOT NULL,session_root_id INTEGER DEFAULT 0 NOT NULL,regular_subject LONGVARCHAR DEFAULT '' NOT NULL,abstract LONGVARCHAR DEFAULT '' NOT NULL,attachment_delete INTEGER DEFAULT 0 NOT NULL,mail_type INTEGER DEFAULT 0 NOT NULL,kMailAttribute_HasFTSIndex INTEGER DEFAULT 0 NOT NULL,exchange_mail_flag INTEGER DEFAULT -1 NOT NULL,mail_download_type INTEGER DEFAULT 0 NOT NULL,mail_avatar_code LONGVARCHAR DEFAULT '' NOT NULL,mail_send_fail INTEGER DEFAULT 0 NOT NULL,mail_read_receipt INTEGER DEFAULT 0 NOT NULL,disiposition_notification_to LONGVARCHAR DEFAULT '' NOT NULL,mail_imported INTEGER DEFAULT 0 NOT NULL,mail_receivedate INTEGER DEFAULT 0 NOT NULL,popdeleteservercache INTEGER DEFAULT 0 NOT NULL,mailparsehugeattachment INTEGER DEFAULT 0 NOT NULL,groupmail_last_sender VARCHAR DEFAULT '' NOT NULL,X_To VARCHAR DEFAULT '' NOT NULL,timed_send_flag INTEGER DEFAULT 0 NOT NULL);
CREATE TABLE mail_box_info(rowid INTEGER PRIMARY KEY,mail_id INTEGER DEFAULT 0 NOT NULL,mail_uid LONGVARCHAR DEFAULT '' NOT NULL,mail_serverkey LONGVARCHAR DEFAULT '' NOT NULL,mail_foldername LONGVARCHAR DEFAULT '' NOT NULL,mail_folderid INTEGER ,mail_xguid LONGVARCHAR DEFAULT '' NOT NULL,mail_upload INTEGER DEFAULT 0 NOT NULL , mail_hidden INTEGER DEFAULT 0 NOT NULL , UNIQUE ( mail_id,mail_folderid ) ON CONFLICT REPLACE );
CREATE TABLE mail_meeting_info(id INTEGER PRIMARY KEY,mailid INTEGER DEFAULT 0 NOT NULL,isOutOfDate INTEGER DEFAULT 0 NOT NULL,startTime INTEGER DEFAULT 0 NOT NULL,endTime INTEGER DEFAULT 0 NOT NULL,timeZone LONGVARCHAR DEFAULT '' NOT NULL,duration LONGVARCHAR DEFAULT '' NOT NULL,location LONGVARCHAR DEFAULT '' NOT NULL,isCancelled INTEGER DEFAULT 0 NOT NULL,associateCalendarId LONGVARCHAR DEFAULT '' NOT NULL,isResponseRequested INTEGER DEFAULT 0 NOT NULL,meetingUid LONGVARCHAR DEFAULT '' NOT NULL,organizer LONGVARCHAR DEFAULT '' NOT NULL,dtstamp LONGVARCHAR DEFAULT '' NOT NULL,calendarUid LONGVARCHAR DEFAULT '' NOT NULL,recurrence LONGVARCHAR DEFAULT '' NOT NULL,attendees LONGVARCHAR DEFAULT '' NOT NULL,sequence INTEGER DEFAULT 0 NOT NULL,isChineseLunar INTEGER DEFAULT 0 NOT NULL);
CREATE TABLE attachmentinfo ( attachmentid INTEGER PRIMARY KEY,mailid INTEGER NOT NULL,displayname LONGVARCHAR DEFAULT '' NOT NULL,filename LONGVARCHAR DEFAULT '' NOT NULL,filetype LONGVARCHAR DEFAULT '' NOT NULL,filesize INTEGER DEFAULT 0 NOT NULL,downloaddate INTEGER DEFAULT 0 NOT NULL,contentid VARCHAR DEFAULT '' NOT NULL,exchangefileuid VARCHAR DEFAULT '' NOT NULL,fileisexist INTEGER DEFAULT 0 NOT NULL,filecontenttype  VARCHAR DEFAULT '' NOT NULL,largefilelocalpath VARCHAR DEFAULT '' NOT NULL,largefiledownloadurl VARCHAR DEFAULT '' NOT NULL,largefileexpiretime INTEGER DEFAULT 0 NOT NULL, FOREIGN KEY(mailid) REFERENCES mailinfo(mailid));
CREATE TABLE body_structure(id INTEGER PRIMARY KEY,item_id INTEGER DEFAULT 0 NOT NULL,item_type LONGVARCHAR DEFAULT '' NOT NULL,body_id LONGVARCHAR DEFAULT '' NOT NULL,content_type LONGVARCHAR DEFAULT '' NOT NULL,content_subtype LONGVARCHAR DEFAULT '' NOT NULL,content_type_params LONGVARCHAR DEFAULT '' NOT NULL,content_description LONGVARCHAR DEFAULT '' NOT NULL,content_transfer_encoding LONGVARCHAR DEFAULT '' NOT NULL,content_line_size LONGVARCHAR DEFAULT '' NOT NULL,content_disposition LONGVARCHAR DEFAULT '' NOT NULL);
CREATE INDEX mail_info_sessionid_index ON mailinfo (session_root_id);
CREATE INDEX mail_info_subject_index ON mailinfo (subject, regular_subject);
CREATE INDEX mail_info_date_index ON mailinfo (date);
CREATE INDEX mail_info_mail_id_index ON mail_box_info (mail_id);
CREATE INDEX mail_info_folder_id_index ON mail_box_info (mail_folderid);
`

func randID() int64 {
	var b [8]byte
	_, _ = rand.Read(b[:])
	var v int64
	for _, x := range b {
		v = (v << 8) | int64(x)
	}
	v &= (1 << 63) - 1
	if v == 0 {
		v = 1
	}
	return v
}

func newUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	h := strings.ToUpper(hex.EncodeToString(b[:]))
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
}

func randHex() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// FindTemplateProfile returns a Foxmail profile directory that contains messages.db.
func FindTemplateProfile(profilesDir string) string {
	entries, err := os.ReadDir(profilesDir)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		p := filepath.Join(profilesDir, e.Name())
		if st, err := os.Stat(filepath.Join(p, "messages.db")); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}

func readTemplateSchema(tplProfile string) ([]string, [][2]string, bool) {
	if tplProfile == "" {
		return nil, nil, false
	}
	dbPath := filepath.Join(tplProfile, "messages.db")
	if st, err := os.Stat(dbPath); err != nil || st.IsDir() {
		return nil, nil, false
	}
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(dbPath)+"?mode=ro&immutable=1")
	if err != nil {
		return nil, nil, false
	}
	defer db.Close()
	rows, err := db.Query(`SELECT type, name, sql FROM sqlite_master WHERE sql IS NOT NULL ORDER BY CASE type WHEN 'table' THEN 0 ELSE 1 END`)
	if err != nil {
		return nil, nil, false
	}
	defer rows.Close()
	var ddl []string
	tables := map[string]bool{}
	for rows.Next() {
		var typ, name, sqlText string
		if rows.Scan(&typ, &name, &sqlText) != nil {
			continue
		}
		low := strings.ToLower(name)
		if typ == "table" {
			tables[low] = true
		}
		if strings.HasPrefix(low, "mail_fts") || strings.HasPrefix(low, "sqlite_") {
			continue
		}
		if strings.Contains(strings.ToLower(sqlText), "virtual table") {
			continue
		}
		ddl = append(ddl, sqlText)
	}
	if !tables["boxes"] || !tables["mailinfo"] || !tables["mail_box_info"] || !tables["meta"] {
		return nil, nil, false
	}
	meta := [][2]string{}
	mrows, err := db.Query(`SELECT key, value FROM meta`)
	if err == nil {
		for mrows.Next() {
			var k, v sql.NullString
			if mrows.Scan(&k, &v) == nil {
				meta = append(meta, [2]string{k.String, v.String})
			}
		}
		mrows.Close()
	}
	return ddl, meta, true
}

// createMailFTS picks the best available implementation: FTS3 when the SQLite build has it,
// then FTS5 with an explicit docid column, then a plain table with the same insert shape.
// modernc.org/sqlite only ships FTS5, so the FTS5 variant is what ships by default.
func createMailFTS(tx *sql.Tx) string {
	if _, err := tx.Exec(`CREATE VIRTUAL TABLE mail_fts USING fts3(subject, "from", "to", text)`); err == nil {
		return "fts3"
	}
	if _, err := tx.Exec(`CREATE VIRTUAL TABLE mail_fts USING fts5(docid UNINDEXED, subject, "from", "to", text)`); err == nil {
		return "fts5"
	}
	_, _ = tx.Exec(`CREATE TABLE mail_fts (docid INTEGER PRIMARY KEY, subject, "from", "to", text)`)
	return "table"
}

// Open creates (or resumes) an account directory.
func Open(outDir, mailbox string, folders []Folder, tplProfile string, resume bool) (*Builder, error) {
	if err := os.MkdirAll(filepath.Join(outDir, "Mail"), 0o755); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(outDir, "config"), 0o755); err != nil {
		return nil, err
	}
	dbPath := filepath.Join(outDir, "messages.db")
	existing := false
	if st, err := os.Stat(dbPath); err == nil && !st.IsDir() {
		if !resume {
			_ = os.Remove(dbPath)
			_ = os.Remove(dbPath + "-wal")
			_ = os.Remove(dbPath + "-shm")
		} else {
			existing = true
		}
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, _ = db.Exec(`PRAGMA busy_timeout=30000`)
	_, _ = db.Exec(`PRAGMA journal_mode=WAL`)
	tx, err := db.Begin()
	if err != nil {
		db.Close()
		return nil, err
	}
	b := &Builder{
		dir: outDir, mailbox: mailbox, db: db, tx: tx, folderHints: folders,
		byRaw: map[string]*Box{}, usedIDs: map[int64]bool{}, uidByBox: map[int64]int{},
	}
	if existing && b.loadExisting() {
		b.resume = true
	} else {
		if err := b.initFresh(folders, tplProfile); err != nil {
			_ = tx.Rollback()
			db.Close()
			return nil, err
		}
	}
	return b, nil
}

func (b *Builder) loadExisting() bool {
	rows, err := b.tx.Query(`SELECT id, title, parentid, serial, capability, type, subtype, serverpath, parentserverpath FROM boxes ORDER BY serial, id`)
	if err != nil {
		return false
	}
	for rows.Next() {
		var box Box
		if rows.Scan(&box.ID, &box.Title, &box.ParentID, &box.Serial, &box.Capability, &box.Type, &box.Subtype,
			&box.ServerPath, &box.ParentServerPath) == nil {
			b.boxes = append(b.boxes, box)
		}
	}
	rows.Close()
	if len(b.boxes) == 0 {
		return false
	}
	for i := range b.boxes {
		bx := &b.boxes[i]
		if bx.ServerPath != "" {
			b.byRaw[bx.ServerPath] = bx
		}
		var maxUID sql.NullInt64
		_ = b.tx.QueryRow(`SELECT COALESCE(MAX(CAST(mail_uid AS INTEGER)),0) FROM mail_box_info WHERE mail_folderid=?`, bx.ID).Scan(&maxUID)
		b.uidByBox[bx.ID] = int(maxUID.Int64)
	}
	rows2, err := b.tx.Query(`SELECT mailid FROM mailinfo`)
	if err == nil {
		for rows2.Next() {
			var id int64
			if rows2.Scan(&id) == nil {
				b.usedIDs[id] = true
			}
		}
		rows2.Close()
	}
	var clsid sql.NullString
	_ = b.tx.QueryRow(`SELECT clsid FROM mailinfo LIMIT 1`).Scan(&clsid)
	if clsid.Valid && clsid.String != "" {
		b.clsid = clsid.String
	} else {
		b.clsid = newUUID()
	}
	var mailFTS sql.NullString
	_ = b.tx.QueryRow(`SELECT sql FROM sqlite_master WHERE name='mail_fts'`).Scan(&mailFTS)
	b.ftsMode = "table"
	low := strings.ToLower(mailFTS.String)
	if strings.Contains(low, "fts3") {
		b.ftsMode = "fts3"
	} else if strings.Contains(low, "fts5") {
		b.ftsMode = "fts5"
	}
	var n int
	_ = b.tx.QueryRow(`SELECT COUNT(*) FROM mailinfo`).Scan(&n)
	b.written = n
	return true
}

func (b *Builder) initFresh(folders []Folder, tplProfile string) error {
	ddl, meta, ok := readTemplateSchema(tplProfile)
	if ok && len(ddl) > 0 {
		for _, stmt := range ddl {
			if _, err := b.tx.Exec(stmt); err != nil {
				return fmt.Errorf("模板库建表失败：%w", err)
			}
		}
	} else {
		if _, err := b.tx.Exec(schemaFallback); err != nil {
			return fmt.Errorf("内置表结构建表失败：%w", err)
		}
		meta = [][2]string{{"last_compatible_version", "24"}, {"version", "48"}}
	}
	b.ftsMode = createMailFTS(b.tx)
	for _, kv := range meta {
		_, _ = b.tx.Exec(`INSERT OR IGNORE INTO meta(key, value) VALUES(?, ?)`, kv[0], kv[1])
	}
	b.clsid = newUUID()
	return b.buildBoxes(folders)
}

func (b *Builder) buildBoxes(folders []Folder) error {
	serial := 0
	junkID := randID()
	seenRaw := map[string]bool{}
	seenID := map[int64]bool{}
	for _, f := range folders {
		raw := strings.TrimSpace(f.Raw)
		disp := strings.TrimSpace(f.Display)
		if disp == "" {
			disp = raw
		}
		if raw == "" && disp == "" {
			continue
		}
		var box Box
		up := strings.ToUpper(raw)
		switch up {
		case "INBOX":
			box = Box{ID: 1, Title: "收件箱", Capability: 2, Type: 1, Subtype: -1, ServerPath: "INBOX"}
		case "DRAFTS":
			box = Box{ID: 2, Title: "草稿", Capability: 2, Type: 2, Subtype: -1, ServerPath: "Drafts"}
		case "SENT MESSAGES", "SENT":
			box = Box{ID: 3, Title: "已发送", Capability: 2, Type: 3, Subtype: -1, ServerPath: "Sent Messages"}
		case "DELETED MESSAGES", "TRASH":
			box = Box{ID: 4, Title: "已删除", Capability: 2, Type: 4, Subtype: -1, ServerPath: "Deleted Messages"}
		case "JUNK", "JUNK E-MAIL", "SPAM":
			box = Box{ID: junkID, Title: "Junk", Capability: 0, Type: 0, Subtype: 151, ServerPath: raw}
		default:
			parts := strings.Split(disp, "/")
			title := parts[len(parts)-1]
			parent := ""
			if i := strings.LastIndex(raw, "/"); i >= 0 {
				parent = raw[:i]
			}
			serial++
			box = Box{ID: randID(), Title: title, Serial: serial, Capability: 0, Type: 0, Subtype: -1, ServerPath: raw, ParentServerPath: parent}
		}
		if seenRaw[box.ServerPath] {
			continue
		}
		for seenID[box.ID] {
			box.ID = randID()
		}
		seenRaw[box.ServerPath] = true
		seenID[box.ID] = true
		b.boxes = append(b.boxes, box)
	}
	for i := range b.boxes {
		bx := &b.boxes[i]
		if bx.ServerPath != "" {
			b.byRaw[bx.ServerPath] = bx
		}
		if _, err := b.tx.Exec(`INSERT INTO boxes(id,title,parentid,serial,capability,type,subtype,serverpath,
			syncstatus,serverkey,parentserverpath,serverpath2010,folderexpanded,folderimported,folderhidden)
			VALUES(?,?,?,?,?,?,?,?,'','',?,'',0,0,0)`,
			bx.ID, bx.Title, bx.ParentID, bx.Serial, bx.Capability, bx.Type, bx.Subtype, bx.ServerPath, bx.ParentServerPath); err != nil {
			return err
		}
	}
	return nil
}

func (b *Builder) matchBox(folderDisplay string) *Box {
	disp := strings.TrimSpace(folderDisplay)
	norm := mailparse.FolderDisplay(disp)
	for _, hint := range b.folderHints {
		if hint.Display == disp || mailparse.FolderDisplay(hint.Display) == norm {
			if bx := b.byRaw[hint.Raw]; bx != nil {
				return bx
			}
		}
	}
	tail := disp
	if i := strings.LastIndex(disp, "/"); i >= 0 {
		tail = disp[i+1:]
	}
	var hits []*Box
	for i := range b.boxes {
		if strings.EqualFold(b.boxes[i].Title, tail) {
			hits = append(hits, &b.boxes[i])
		}
	}
	if len(hits) == 1 {
		return hits[0]
	}
	return nil
}

// ExistingCount reports how many messages were already stored for a folder (resume support).
func (b *Builder) ExistingCount(folderDisplay string) int {
	if bx := b.matchBox(folderDisplay); bx != nil {
		return b.uidByBox[bx.ID]
	}
	return 0
}

// Checkpoint commits the progress written so far and starts a new transaction,
// so an interrupted service restart can resume from the partially written directory.
func (b *Builder) Checkpoint() error {
	if b.tx == nil {
		return nil
	}
	if err := b.tx.Commit(); err != nil {
		b.tx = nil
		return err
	}
	tx, err := b.db.Begin()
	if err != nil {
		b.tx = nil
		return err
	}
	b.tx = tx
	return nil
}
func (b *Builder) AddMail(folderDisplay string, raw []byte) (bool, error) {
	box := b.matchBox(folderDisplay)
	if box == nil || len(raw) == 0 {
		return false, nil
	}
	h := mailparse.ReadHeader(raw)
	subject := strings.TrimSpace(mailparse.DecodeHeader(h.Get("Subject")))
	subject = strings.NewReplacer("\r", " ", "\n", " ").Replace(subject)
	fromS := mailparse.FoxmailAddrList(h.Get("From"))
	toS := mailparse.FoxmailAddrList(h.Get("To"))
	ts := time.Now().Unix()
	tz := ""
	if t, err := mail.ParseDate(strings.TrimSpace(h.Get("Date"))); err == nil {
		ts = t.Unix()
		if _, off := t.Zone(); off == 8*3600 {
			tz = "CST"
		}
	}
	pm := mailparse.Parse(raw)
	att := len(pm.Attachments)
	if subject == "" {
		subject = "(无主题)"
	}
	mid := randID()
	for b.usedIDs[mid] {
		mid = randID()
	}
	b.usedIDs[mid] = true
	messageID := pm.MessageID
	if messageID == "" {
		messageID = fmt.Sprintf("%d@foxmail-archive.local", mid)
	}
	if _, err := b.tx.Exec(`INSERT INTO mailinfo(mailid,clsid,subject,sender,from_,to_,date,timezone,size,
		attachment,readstat,deliverstat,messageid,regular_subject,fileexist,mail_type)
		VALUES(?,?,?,?,?,?,?,?,?,?,1,0,?,?,0,0)`,
		mid, b.clsid, subject, fromS, fromS, toS, ts, tz, len(raw), att, messageID, subject); err != nil {
		return false, err
	}
	dir := filepath.Join(b.dir, "Mail", fmt.Sprintf("%d", (mid>>5)&31), fmt.Sprintf("%d", mid&31))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false, err
	}
	if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%d.mail", mid)), raw, 0o644); err != nil {
		return false, err
	}
	uid := b.uidByBox[box.ID] + 1
	b.uidByBox[box.ID] = uid
	if _, err := b.tx.Exec(`INSERT INTO mail_box_info(rowid,mail_id,mail_uid,mail_serverkey,mail_foldername,
		mail_folderid,mail_xguid,mail_upload,mail_hidden) VALUES(?,?,?,'',?,?,'',0,0)`,
		randID(), mid, uid, box.ServerPath, box.ID); err != nil {
		return false, err
	}
	_, _ = b.tx.Exec(`INSERT INTO mail_fts(docid,subject,"from","to",text) VALUES(?,?,?,?,?)`, mid, subject, fromS, toS, "")
	b.written++
	return true, nil
}

// Close commits the index, writes config/key_value.db and the marker file.
func (b *Builder) Close() (int, int, error) {
	if b.tx != nil {
		if err := b.tx.Commit(); err != nil {
			_ = b.tx.Rollback()
			b.tx = nil
			_ = b.db.Close()
			return b.written, len(b.boxes), err
		}
		b.tx = nil
	}
	if b.db != nil {
		_ = b.db.Close()
		b.db = nil
	}
	if err := b.writeConfig(); err != nil {
		return b.written, len(b.boxes), err
	}
	marker := map[string]any{
		"tool":        "foxmail_archive",
		"mailbox":     b.mailbox,
		"imported_at": time.Now().Format("2006-01-02 15:04:05"),
	}
	if data, err := json.Marshal(marker); err == nil {
		_ = os.WriteFile(filepath.Join(b.dir, MarkerFile), data, 0o644)
	}
	return b.written, len(b.boxes), nil
}

func (b *Builder) writeConfig() error {
	dbPath := filepath.Join(b.dir, "config", "key_value.db")
	if _, err := os.Stat(dbPath); err == nil {
		return nil
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return err
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE key_value(id INTEGER PRIMARY KEY AUTOINCREMENT, key VARCHAR NOT NULL, val VARCHAR DEFAULT '' NOT NULL)`); err != nil {
		return err
	}
	if _, err := db.Exec(`CREATE UNIQUE INDEX key_value_idx ON key_value(key)`); err != nil {
		return err
	}
	mailbox := b.mailbox
	local := mailbox
	if i := strings.IndexByte(mailbox, '@'); i > 0 {
		local = mailbox[:i]
	}
	kv := [][2]string{
		{"avatar_upgraded", "1"}, {"bind_account", mailbox}, {"bind_account_type", "1"},
		{"bind_secondpassword", ""}, {"connected", "0"}, {"enablesign", "0"},
		{"exchange_msgroot_name", ""}, {"exchangename", mailbox}, {"exchangepassword", ""},
		{"exchangeserver", ""}, {"firstuse", "0"}, {"imap_SSL_port", "993"},
		{"imap_hierarchy_delimiter", "/"}, {"imapname", mailbox}, {"imappassword", ""},
		{"imapport", "143"}, {"imapserver", ""}, {"imapsupportSSL", "1"},
		{"imigrate_from_leveldb", "1"}, {"name", mailbox}, {"nickname", local},
		{"nicknameconfirmed", "0"}, {"pop3_SSL_port", "995"}, {"pop3name", mailbox},
		{"pop3password", ""}, {"pop3port", "110"}, {"pop3server", ""}, {"pop3supportSSL", "1"},
		{"protocol", "1"}, {"qq_password", ""}, {"rand_key", randHex()},
		{"receive_count_of_load_more", "100"}, {"refresh_boxlist", "0"}, {"showname", mailbox},
		{"sign", ""}, {"smapname", mailbox}, {"smapassword", ""}, {"smapport", "25"},
		{"smapserver", ""}, {"smtp_SSL_port", "465"}, {"smtpsupportSSL", "1"},
		{"sync_falg_done", "1"}, {"version", "3"}, {"wd_filesizelimited", "2048"},
		{"wd_storage", "32768"}, {"wd_storageday", "30"}, {"wd_usage", "0"},
	}
	for _, p := range kv {
		if _, err := db.Exec(`INSERT INTO key_value(key, val) VALUES(?, ?)`, p[0], p[1]); err != nil {
			return err
		}
	}
	return nil
}

// BuildFromZip creates a complete Foxmail account directory from an archive zip.
func BuildFromZip(outDir, mailbox, zipPath string, folders []Folder, tplProfile string) (int, int, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return 0, 0, err
	}
	defer zr.Close()
	if len(folders) == 0 {
		seen := map[string]bool{}
		for _, f := range zr.File {
			if f.FileInfo().IsDir() || !strings.HasSuffix(strings.ToLower(f.Name), ".eml") {
				continue
			}
			disp := mailparse.NormalizeArchiveFolder(f.Name)
			if !seen[disp] {
				seen[disp] = true
				folders = append(folders, Folder{Raw: disp, Display: disp})
			}
		}
	}
	b, err := Open(outDir, mailbox, folders, tplProfile, false)
	if err != nil {
		return 0, 0, err
	}
	for _, f := range zr.File {
		if f.FileInfo().IsDir() || !strings.HasSuffix(strings.ToLower(f.Name), ".eml") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			continue
		}
		raw, rerr := io.ReadAll(rc)
		_ = rc.Close()
		if rerr != nil {
			continue
		}
		if _, err := b.AddMail(mailparse.NormalizeArchiveFolder(f.Name), raw); err != nil {
			_, _, _ = b.Close()
			return 0, 0, err
		}
	}
	w, bc, err := b.Close()
	return w, bc, err
}

// SafeDirName normalizes a mailbox into a safe account directory name (legacy behavior: lowercase).
func SafeDirName(mailbox string) string {
	name := strings.ToLower(strings.TrimSpace(mailbox))
	name = mailparse.SafeFilename(name, 80)
	if name == "" {
		return "unknown"
	}
	return name
}
