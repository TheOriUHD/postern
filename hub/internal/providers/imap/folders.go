package imap

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"sort"
	"strings"

	goimap "github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"golang.org/x/text/unicode/norm"

	"postern/hub/internal/provider"
)

// folderInfo is what the adapter knows about a remote mailbox.
type folderInfo struct {
	provider.Folder
	attrs  []goimap.MailboxAttr
	sync   bool // messages are synced (false for containers and Gmail virtual folders)
	status *goimap.StatusData
}

// specialUseRoles maps RFC 6154 attributes to roles.
var specialUseRoles = map[goimap.MailboxAttr]provider.FolderRole{
	goimap.MailboxAttrSent:      provider.RoleSent,
	goimap.MailboxAttrDrafts:    provider.RoleDrafts,
	goimap.MailboxAttrTrash:     provider.RoleTrash,
	goimap.MailboxAttrJunk:      provider.RoleSpam,
	goimap.MailboxAttrArchive:   provider.RoleArchive,
	goimap.MailboxAttrAll:       provider.RoleAll,
	goimap.MailboxAttrImportant: provider.RoleImportant,
	goimap.MailboxAttrFlagged:   provider.RoleStarred,
}

// nameRoles are case-insensitive name heuristics (last path component or
// full display path) for servers without SPECIAL-USE, in several languages.
var nameRoles = map[string]provider.FolderRole{}

// nameRank is each name's place in the lists below: of two folders that look
// equally right, the one with the more usual name is taken.
var nameRank = map[string]int{}

func init() {
	add := func(role provider.FolderRole, names ...string) {
		for _, n := range names {
			nameRoles[strings.ToLower(n)] = role
			nameRank[strings.ToLower(n)] = len(nameRank)
		}
	}
	add(provider.RoleSent, "sent", "sent items", "sent messages", "sent mail", "sent-mail", "outbox sent", "gesendet",
		"gesendete objekte", "gesendete elemente", "gesendete nachrichten", "envoyés", "envoyes", "éléments envoyés",
		"messages envoyés", "enviados", "elementos enviados", "itens enviados", "inviati", "posta inviata",
		"verzonden", "verzonden items", "skickat", "skickade objekt", "sendt", "sendte elementer", "sendte",
		"lähetetyt", "wysłane", "odeslané", "отправленные", "送信済み", "送信済みメール", "已发送", "已傳送", "보낸편지함",
		"gesendete e-mails", "gesendete mails", "sent-items", "elementi inviati", "verzonden berichten", "mensajes enviados")
	add(provider.RoleDrafts, "drafts", "draft", "entwürfe", "entwurf", "brouillons", "borradores", "rascunhos", "bozze",
		"concepten", "utkast", "kladder", "luonnokset", "kopie robocze", "koncepty", "черновики", "下書き", "草稿", "임시보관함",
		"entwuerfe")
	add(provider.RoleTrash, "trash", "deleted", "deleted items", "deleted messages", "bin", "papierkorb",
		"gelöschte objekte", "gelöschte elemente", "corbeille", "éléments supprimés", "papelera", "elementos eliminados",
		"lixeira", "itens excluídos", "cestino", "posta eliminata", "prullenbak", "verwijderde items", "papperskorgen",
		"borttagna objekt", "papirkurv", "slettede elementer", "roskakori", "poistetut", "kosz", "koš", "корзина",
		"удаленные", "ゴミ箱", "已删除", "垃圾箱", "휴지통",
		"gelöscht", "gelöschte nachrichten", "deleted-items", "elements supprimes", "messages supprimés", "elementi eliminati", "verwijderde berichten", "mensajes eliminados")
	add(provider.RoleSpam, "spam", "junk", "junk e-mail", "junk email", "junk mail", "bulk mail", "bulk", "spamverdacht",
		"unerwünscht", "courrier indésirable", "indésirables", "pourriel", "correo no deseado", "lixo eletrônico",
		"posta indesiderata", "ongewenste e-mail", "ongewenst", "skräppost", "uønsket e-post", "søppelpost",
		"roskaposti", "nevyžádaná pošta", "спам", "迷惑メール", "垃圾邮件", "스팸메일함",
		"junk-e-mail", "junk-email", "junk-mail", "spam-verdacht", "courrier indesirable", "correo basura", "ongewenste email", "unerwünschte werbung")
	add(provider.RoleArchive, "archive", "archives", "archiv", "archivo", "archivio", "archief", "arkiv", "arkisto",
		"archiwum", "archivovat", "архив", "アーカイブ", "存档", "归档", "보관함")
}

// roleByName matches a folder's name, or its whole path, against the usual
// names. Names a Mac created arrive decomposed (e + a combining accent).
func roleByName(name, path string) (provider.FolderRole, int, bool) {
	for _, c := range []string{name, path} {
		c = strings.ToLower(norm.NFC.String(c))
		if r, ok := nameRoles[c]; ok {
			return r, nameRank[c], true
		}
	}
	return "", 0, false
}

// unsureNames are the folders that share a role by name with another one: which
// of them holds mail decides (classify).
func unsureNames(datas []*goimap.ListData, delim rune) []string {
	by := map[provider.FolderRole][]string{}
	for _, d := range datas {
		leaf := d.Mailbox
		sep := d.Delim
		if sep == 0 {
			sep = delim
		}
		if i := strings.LastIndex(leaf, string(sep)); sep != 0 && i >= 0 {
			leaf = leaf[i+len(string(sep)):]
		}
		if r, _, ok := roleByName(leaf, d.Mailbox); ok && !hasSpecialUse(d.Attrs) {
			by[r] = append(by[r], d.Mailbox)
		}
	}
	var out []string
	for _, names := range by {
		if len(names) > 1 {
			out = append(out, names...)
		}
	}
	return out
}

// gmailPrefixes are Gmail's system folder containers.
var gmailPrefixes = []string{"[Gmail]", "[Google Mail]"}

func (a *Adapter) gmailContainer(name string) (string, bool) {
	if !a.gmail {
		return "", false
	}
	for _, p := range gmailPrefixes {
		if name == p {
			return p, true
		}
	}
	return "", false
}

// displayPath converts a remote name to a "/"-joined display path, removing
// the personal namespace prefix (INBOX. on Courier/Cyrus) and Gmail's
// "[Gmail]/" container.
func (a *Adapter) displayPath(name string, delim rune) string {
	if name == "INBOX" {
		return "Inbox"
	}
	if a.nsPrefix != "" && strings.HasPrefix(name, a.nsPrefix) && name != strings.TrimSuffix(a.nsPrefix, string(delim)) {
		name = strings.TrimPrefix(name, a.nsPrefix)
	}
	if a.gmail && delim != 0 {
		for _, p := range gmailPrefixes {
			if strings.HasPrefix(name, p+string(delim)) {
				name = strings.TrimPrefix(name, p+string(delim))
			}
		}
	}
	if delim == 0 {
		return name
	}
	parts := strings.Split(name, string(delim))
	for i := range parts {
		parts[i] = strings.ReplaceAll(parts[i], "/", "∕") // keep "/" as the only separator
	}
	return strings.Join(parts, "/")
}

// listFolders runs LIST and classifies the result. It updates a.folders.
func (a *Adapter) listFolders(ctx context.Context) ([]*folderInfo, error) {
	var datas []*goimap.ListData
	err := a.do(ctx, func(c *imapclient.Client) error {
		var opts *goimap.ListOptions
		ext := a.caps.Has(goimap.CapListExtended) || a.caps.Has(goimap.CapIMAP4rev2)
		if ext {
			opts = &goimap.ListOptions{ReturnSpecialUse: a.caps.Has(goimap.CapSpecialUse)}
			if a.caps.Has(goimap.CapListStatus) || a.caps.Has(goimap.CapIMAP4rev2) {
				opts.ReturnStatus = a.statusOptions()
			}
		}
		var err error
		datas, err = c.List("", "*", opts).Collect()
		if err != nil || (opts != nil && opts.ReturnStatus != nil) {
			return err
		}
		// No counts with the list: ask for those that decide between two
		// folders for the same thing.
		unsure := unsureNames(datas, a.delim)
		for _, d := range datas {
			if slices.Contains(unsure, d.Mailbox) {
				if st, e := c.Status(d.Mailbox, a.statusOptions()).Wait(); e == nil {
					d.Status = st
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return a.classify(datas), nil
}

func (a *Adapter) statusOptions() *goimap.StatusOptions {
	return &goimap.StatusOptions{
		NumMessages:   true,
		UIDNext:       true,
		UIDValidity:   true,
		NumUnseen:     true,
		HighestModSeq: a.condstore(),
	}
}

func (a *Adapter) condstore() bool {
	return a.caps.Has(goimap.CapCondStore) || a.caps.Has(goimap.CapQResync)
}

// classify assigns roles, paths and parents.
func (a *Adapter) classify(datas []*goimap.ListData) []*folderInfo {
	byName := map[string]*goimap.ListData{}
	for _, d := range datas {
		if hasAttr(d.Attrs, goimap.MailboxAttrNonExistent) {
			continue
		}
		if strings.EqualFold(d.Mailbox, "INBOX") {
			d.Mailbox = "INBOX"
		}
		byName[d.Mailbox] = d
	}
	names := make([]string, 0, len(byName))
	for n := range byName {
		names = append(names, n)
	}
	sort.Strings(names)

	taken := map[provider.FolderRole]bool{}
	infos := map[string]*folderInfo{}
	var out []*folderInfo
	// Pass 1: INBOX and special-use attributes.
	for _, n := range names {
		d := byName[n]
		delim := d.Delim
		if delim == 0 {
			delim = a.delim
		}
		fi := &folderInfo{attrs: d.Attrs, status: d.Status}
		fi.RemoteID = n
		fi.Path = a.displayPath(n, delim)
		fi.Name = fi.Path
		if i := strings.LastIndex(fi.Path, "/"); i >= 0 {
			fi.Name = fi.Path[i+1:]
		}
		fi.Selectable = !hasAttr(d.Attrs, goimap.MailboxAttrNoSelect)
		fi.Role = provider.RoleCustom
		fi.Total, fi.Unread = -1, -1
		if d.Status != nil {
			if d.Status.NumMessages != nil {
				fi.Total = int(*d.Status.NumMessages)
			}
			if d.Status.NumUnseen != nil {
				fi.Unread = int(*d.Status.NumUnseen)
			}
		}
		if n == "INBOX" {
			fi.Role = provider.RoleInbox
			fi.Name = "Inbox"
			taken[provider.RoleInbox] = true
		} else {
			for _, at := range d.Attrs {
				if r, ok := specialUseRoles[at]; ok && !taken[r] {
					fi.Role = r
					taken[r] = true
					break
				}
			}
		}
		// Parent: the containing mailbox, if listed (and not a hidden
		// container).
		if delim != 0 {
			if i := strings.LastIndex(n, string(delim)); i > 0 {
				parent := n[:i]
				if _, ok := byName[parent]; ok {
					if _, hidden := a.gmailContainer(parent); !hidden && parent+string(delim) != a.nsPrefix {
						fi.ParentRemoteID = parent
					}
				}
			}
		}
		infos[n] = fi
		out = append(out, fi)
	}
	// Pass 2: the usual names, for roles no special-use attribute gave. Of
	// several candidates: near the top first, then one that holds mail, then
	// the more usual name. So the app uses the folder the person already has
	// and never makes a second one.
	type candidate struct {
		fi   *folderInfo
		rank int
	}
	found := map[provider.FolderRole][]candidate{}
	for _, fi := range out {
		if fi.Role != provider.RoleCustom || !fi.Selectable || hasSpecialUse(fi.attrs) {
			continue
		}
		if r, rank, ok := roleByName(fi.Name, fi.Path); ok && !taken[r] {
			found[r] = append(found[r], candidate{fi, rank})
		}
	}
	for r, cs := range found {
		sort.SliceStable(cs, func(i, j int) bool {
			a, b := cs[i], cs[j]
			if d, e := strings.Count(a.fi.Path, "/"), strings.Count(b.fi.Path, "/"); d != e {
				return d < e
			}
			if m, n := a.fi.Total > 0, b.fi.Total > 0; m != n {
				return m
			}
			return a.rank < b.rank
		})
		cs[0].fi.Role = r
		taken[r] = true
	}
	// Sync policy.
	var result []*folderInfo
	for _, fi := range out {
		fi.sync = fi.Selectable
		if a.gmail {
			if _, hidden := a.gmailContainer(fi.RemoteID); hidden {
				continue // "[Gmail]" container is not reported
			}
			switch fi.Role {
			case provider.RoleAll, provider.RoleImportant, provider.RoleStarred:
				// Duplicates of other folders: never synced or reported;
				// All Mail stays known as the archive target.
				fi.sync = false
			}
		}
		result = append(result, fi)
	}
	sort.SliceStable(result, func(i, j int) bool {
		ri, rj := roleOrder(result[i].Role), roleOrder(result[j].Role)
		if ri != rj {
			return ri < rj
		}
		return result[i].Path < result[j].Path
	})
	a.folders = map[string]*folderInfo{}
	for _, fi := range result {
		a.folders[fi.RemoteID] = fi
	}
	return result
}

func hasAttr(attrs []goimap.MailboxAttr, want goimap.MailboxAttr) bool {
	for _, a := range attrs {
		if strings.EqualFold(string(a), string(want)) {
			return true
		}
	}
	return false
}

func hasSpecialUse(attrs []goimap.MailboxAttr) bool {
	for _, a := range attrs {
		if _, ok := specialUseRoles[a]; ok {
			return true
		}
	}
	return false
}

// roleOrder is the sync priority: inbox first, trash and spam last.
func roleOrder(r provider.FolderRole) int {
	switch r {
	case provider.RoleInbox:
		return 0
	case provider.RoleSent:
		return 1
	case provider.RoleDrafts:
		return 2
	case provider.RoleArchive:
		return 3
	case provider.RoleCustom:
		return 4
	case provider.RoleSpam:
		return 6
	case provider.RoleTrash:
		return 7
	}
	return 5
}

// reported returns the folders shown to the engine (Gmail virtual folders
// excluded).
func reported(infos []*folderInfo) []provider.Folder {
	out := make([]provider.Folder, 0, len(infos))
	for _, fi := range infos {
		if !fi.sync && fi.Selectable {
			continue
		}
		out = append(out, fi.Folder)
	}
	return out
}

func folderHash(fs []provider.Folder) string {
	lines := make([]string, len(fs))
	for i, f := range fs {
		sel := "0"
		if f.Selectable {
			sel = "1"
		}
		lines[i] = f.RemoteID + "\x00" + string(f.Role) + "\x00" + f.Path + "\x00" + f.ParentRemoteID + "\x00" + sel
	}
	sort.Strings(lines)
	h := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return hex.EncodeToString(h[:8])
}

// folderByRole returns the folder with role r (nil if none). It includes
// Gmail virtual folders (All Mail is the archive target).
func (a *Adapter) folderByRole(r provider.FolderRole) *folderInfo {
	for _, fi := range a.folders {
		if fi.Role == r && fi.Selectable {
			return fi
		}
	}
	return nil
}
