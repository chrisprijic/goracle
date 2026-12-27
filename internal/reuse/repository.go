package reuse

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/chrisprijic/goracle/internal/tool"
)

// Each name stands for a checkout's folder in stored text. Windows also
// writes the folder with slashes, as in a Go stack trace, and with doubled
// backslashes, as in a quoted string. A file URL escapes it.
const (
	rootName       = "<oracle-gaps:repo>"
	slashRootName  = "<oracle-gaps:repo:slash>"
	quotedRootName = "<oracle-gaps:repo:quoted>"
	urlRootName    = "<oracle-gaps:repo:url>"
)

// hookVariables tie Git to one repository. Git sets them for a hook, and a
// check that the hook starts must not take each folder for that repository.
// They are those of git rev-parse --local-env-vars.
var hookVariables = []string{
	"GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_COMMON_DIR", "GIT_CONFIG", "GIT_CONFIG_COUNT", "GIT_CONFIG_PARAMETERS",
	"GIT_DIR", "GIT_GRAFT_FILE", "GIT_IMPLICIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_NO_REPLACE_OBJECTS",
	"GIT_OBJECT_DIRECTORY", "GIT_PREFIX", "GIT_REPLACE_REF_BASE", "GIT_SHALLOW_FILE", "GIT_WORK_TREE",
}

// repository is the git repository that holds a package.
type repository struct {
	root     string // the checkout's top folder, or the package outside git
	identity string // the same in every checkout of the repository
}

// repositoryOf finds the repository of pkg, a real path. Its identity is its
// origin remote, or its first commit when it has none. Outside git it is the
// package's own path, which no other checkout has.
func repositoryOf(ctx context.Context, pkg string) repository {
	top := git(ctx, pkg, "rev-parse", "--show-toplevel")
	if top == "" {
		return repository{pkg, "path:" + filepath.ToSlash(pkg)}
	}
	root := filepath.FromSlash(top)
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real
	}
	identity := identityAt(ctx, pkg, map[string]bool{filepath.ToSlash(root): true})
	if identity == "" {
		identity = "path:" + filepath.ToSlash(root)
	}
	return repository{root, identity}
}

// identityAt is the identity of the repository at dir, or empty when there
// is none. An origin that is a folder on this machine names the repository
// there, so a clone of a checkout has the checkout's identity. passed holds
// the folders already followed.
func identityAt(ctx context.Context, dir string, passed map[string]bool) string {
	if remote := git(ctx, dir, "config", "--get", "remote.origin.url"); remote != "" {
		local, ok := localOrigin(remote)
		if !ok {
			return "remote:" + normalizeRemote(remote)
		}
		if !passed[local] {
			passed[local] = true
			if identity := identityAt(ctx, local, passed); identity != "" {
				return identity
			}
		}
	}
	commits := strings.Fields(git(ctx, dir, "rev-list", "--max-parents=0", "HEAD"))
	if len(commits) == 0 {
		return ""
	}
	return "commit:" + slices.Min(commits)
}

// localOrigin is the folder that a remote on this machine names.
func localOrigin(remote string) (string, bool) {
	if path, ok := strings.CutPrefix(remote, "file://"); ok {
		if decoded, err := url.PathUnescape(path); err == nil {
			path = decoded
		}
		return path, true
	}
	return remote, localPath.MatchString(remote)
}

var (
	localPath = regexp.MustCompile(`^(/|[A-Za-z]:[\\/])`)
	protocols = regexp.MustCompile(`(?i)^[a-z][a-z0-9+.-]*://`)
	user      = regexp.MustCompile(`^[^@/]*@`)
	port      = regexp.MustCompile(`^([^/:]+):\d+(/|$)`)
	scpHost   = regexp.MustCompile(`^([^/:]{2,}):`)
)

// normalizeRemote removes what differs between two spellings of one remote:
// its protocol, user, token, port and .git, and a host's letter case.
// git@github.com:o/r.git and https://github.com/O/r are both github.com/o/r.
func normalizeRemote(remote string) string {
	s := protocols.ReplaceAllString(strings.TrimSpace(remote), "")
	s = user.ReplaceAllString(s, "")
	s = port.ReplaceAllString(s, "$1$2")
	s = scpHost.ReplaceAllString(s, "$1/")
	s = strings.TrimSuffix(strings.TrimRight(s, "/"), ".git")
	if strings.HasPrefix(s, "/") {
		return s
	}
	return strings.ToLower(s)
}

// storeKey names the store of the package at path in the repository. Every
// checkout of the repository gives the same key, and so does upstream.
func (r repository) storeKey(path string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.Encode([]string{r.identity, path}) // strings always encode
	sum := sha1.Sum(bytes.TrimSpace(b.Bytes()))
	return hex.EncodeToString(sum[:])[:16]
}

// Portable is text that names this checkout's folder, in the form a store
// keeps, and Local is such text for this checkout.
func (in Inputs) Portable(text string) string { return in.repo.portable(text) }

// Local undoes Portable.
func (in Inputs) Local(text string) string { return in.repo.local(text) }

// portable replaces this checkout's folder in text with a placeholder, so
// that the text is the same in every checkout.
func (r repository) portable(text string) string {
	text = replaceFolder(text, r.root, rootName)
	text = replaceFolder(text, filepath.ToSlash(r.root), slashRootName)
	text = replaceFolder(text, quoted(r.root), quotedRootName)
	return replaceFolder(text, fileURL(r.root), urlRootName)
}

// local undoes portable, with this checkout's folder.
func (r repository) local(text string) string {
	return strings.NewReplacer(rootName, r.root, slashRootName, filepath.ToSlash(r.root), quotedRootName, quoted(r.root), urlRootName, fileURL(r.root)).Replace(text)
}

// quoted is a Windows path as a quoted string holds it.
func quoted(path string) string { return strings.ReplaceAll(path, `\`, `\\`) }

// fileURL is the file URL of an absolute path, or empty for none.
func fileURL(path string) string {
	if path == "" {
		return ""
	}
	// A Windows path starts with its drive: file:///C:/w.
	return (&url.URL{Scheme: "file", Path: "/" + strings.TrimPrefix(filepath.ToSlash(path), "/")}).String()
}

// replaceFolder replaces each folder in text that is a whole path or the
// start of one: /w/repo in "/w/repo/a.go", and not in "/w/repo-2" or
// "/x/w/repo". No folder is in no text.
func replaceFolder(text, folder, name string) string {
	if folder == "" {
		return text
	}
	var b strings.Builder
	for from := 0; ; {
		i := strings.Index(text[from:], folder)
		if i < 0 {
			b.WriteString(text[from:])
			return b.String()
		}
		start, end := from+i, from+i+len(folder)
		b.WriteString(text[from:start])
		if (start == 0 || !inPath(text[start-1])) && (end == len(text) || strings.IndexByte("/\\\"'`:\n", text[end]) >= 0) {
			b.WriteString(name)
		} else {
			b.WriteString(folder)
		}
		from = end
	}
}

// inPath reports whether a byte before a path would make it part of a longer
// one.
func inPath(c byte) bool {
	return c >= 0x80 || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("_.~+@%/-", c) >= 0
}

// git is the trimmed output of a git command in dir, or empty when it fails.
func git(ctx context.Context, dir string, args ...string) string {
	cmd := tool.Command(ctx, dir, "git", args...)
	cmd.Env = slices.DeleteFunc(os.Environ(), func(v string) bool {
		name, _, _ := strings.Cut(v, "=")
		return slices.Contains(hookVariables, envName(name))
	})
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
