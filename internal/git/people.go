package git

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Signature is who made a commit, as .mailmap has it, and when it was committed.
type Signature struct {
	Name, Email string
	Time        time.Time
}

// signatureFormat is a signature in the format of git log. The name comes last,
// because it can have any character.
const signatureFormat = "%ct%x1f%aE%x1f%aN"

func parseSignature(s string) (Signature, error) {
	date, rest, _ := strings.Cut(s, "\x1f")
	email, name, _ := strings.Cut(rest, "\x1f")
	seconds, err := strconv.ParseInt(date, decimal, int64Bits)
	if err != nil {
		return Signature{}, fmt.Errorf("cannot parse git log output: %q", s)
	}
	return Signature{Name: printable(name), Email: email, Time: time.Unix(seconds, 0)}, nil
}

// ReadSignatures returns who made each commit that leads to HEAD, newest first,
// in the whole repository that dir is in. The errors are those of ReadHistory.
func ReadSignatures(dir string) ([]Signature, error) {
	if _, err := repoPrefix(dir); err != nil {
		return nil, err
	}
	if !hasCommits(dir) {
		return nil, nil
	}
	out, err := runGit(dir, "log", "--no-show-signature", "--no-color", "--encoding=UTF-8", "-z", "--format=tformat:"+signatureFormat, "HEAD", "--")
	if err != nil {
		return nil, err
	}
	return parseSignatures(out)
}

func parseSignatures(out string) ([]Signature, error) {
	var signatures []Signature
	for entry := range strings.SplitSeq(strings.TrimSuffix(out, "\x00"), "\x00") {
		signature, err := parseSignature(entry)
		if err != nil {
			return nil, err
		}
		signatures = append(signatures, signature)
	}
	return signatures, nil
}

// Person is someone with one or more names and email addresses.
type Person struct {
	Number int    // By first commit, from 1
	Name   string // To show: the latest one, or a made-up one if people are anonymous
}

// People finds the person behind a name and an email address.
type People struct {
	Anonymous bool
	byKey     map[string]*Person
	names     map[string]bool // The ones in use
}

// NewPeople finds out which signatures are of the same person: those with the
// same email address, or with the same name if it has more than one word.
// Signatures are newest first.
func NewPeople(signatures []Signature, anonymous bool) *People {
	groups := identityGroups{}
	for _, s := range signatures {
		groups.join(identityKeys(s.Name, s.Email))
	}
	type member struct{ first, last Signature }
	members := map[string]*member{}
	var order []string
	for _, s := range slices.Backward(signatures) {
		root := groups.root(identityKeys(s.Name, s.Email)[0])
		m := members[root]
		if m == nil {
			m = &member{first: s, last: s}
			members[root] = m
			order = append(order, root)
		}
		if s.Time.Before(m.first.Time) {
			m.first = s
		}
		if !s.Time.Before(m.last.Time) {
			m.last = s
		}
	}
	slices.SortStableFunc(order, func(a, b string) int { return members[a].first.Time.Compare(members[b].first.Time) })

	people := &People{Anonymous: anonymous, byKey: map[string]*Person{}, names: map[string]bool{}}
	byRoot := map[string]*Person{}
	for _, root := range order {
		byRoot[root] = people.add(members[root].last.Name)
	}
	for key := range groups {
		people.byKey[key] = byRoot[groups.root(key)]
	}
	return people
}

// add gives the next person a number and a name that nobody else has.
func (p *People) add(name string) *Person {
	person := &Person{Number: len(p.names) + 1, Name: name}
	if p.Anonymous {
		person.Name = fmt.Sprintf("Author %d", person.Number)
	}
	for others := 1; p.names[person.Name]; others++ {
		person.Name = fmt.Sprintf("%s (%d)", name, others+1)
	}
	p.names[person.Name] = true
	return person
}

// Of returns the person with the name and email address. Someone who is not in
// the signatures, such as the author of a submodule, is added to the people.
func (p *People) Of(name, email string) *Person {
	keys := identityKeys(name, email)
	var person *Person
	for _, key := range keys {
		person = cmp.Or(person, p.byKey[key])
	}
	if person == nil {
		person = p.add(name)
	}
	for _, key := range keys {
		if p.byKey[key] == nil {
			p.byKey[key] = person
		}
	}
	return person
}

// privateAddress is an address that GitHub gives out to hide the real one. Older
// ones have no number.
var privateAddress = regexp.MustCompile(`^(?:\d+\+)?([^@]+)@users\.noreply\.github\.com$`)

// identityKeys returns what identifies a person, at least one key.
func identityKeys(name, email string) []string {
	words := strings.Fields(strings.ToLower(name))
	email = privateAddress.ReplaceAllString(strings.ToLower(strings.TrimSpace(email)), "$1@users.noreply.github.com")
	var keys []string
	if email != "" {
		keys = append(keys, "email "+email)
	}
	if len(words) > 1 || email == "" { // One word can be a machine or a first name
		keys = append(keys, "name "+strings.Join(words, " "))
	}
	return keys
}

// identityGroups has a parent for each key. The keys of a group lead to the same
// root, which is its own parent.
type identityGroups map[string]string

func (g identityGroups) root(key string) string {
	for g[key] != key {
		g[key] = g[g[key]]
		key = g[key]
	}
	return key
}

func (g identityGroups) join(keys []string) {
	for _, key := range keys {
		if _, known := g[key]; !known {
			g[key] = key
		}
		g[g.root(key)] = g.root(keys[0])
	}
}
