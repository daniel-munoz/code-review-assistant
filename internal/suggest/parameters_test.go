package suggest

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// signatures returns those of the functions, which each take one line.
func signatures(t *testing.T, language, code string) []Signature {
	t.Helper()
	s := parse(t, language, code)
	var found []Signature
	for i, line := range strings.Split(code, "\n") {
		if strings.Contains(line, "(") {
			name := strings.Fields(line[:strings.Index(line, "(")])
			f := Function{Name: name[len(name)-1], Line: i + 1, EndLine: i + 1, Parameters: strings.Count(line, ",") + 1}
			if language == "python" {
				f.EndLine++
			}
			found = append(found, s.Signature("file", f))
		}
	}
	return found
}

func TestGroup_ParametersThatGoTogether(t *testing.T) {
	for language, code := range map[string]string{
		"go": `package p
func F(host string, port, retries int, user string, a, b int) {}
func G(user, host string, port int) {}
func H(user string, host int, port int) {}`,
		"python": `def F(host: str, port: int, retries, user, a, b):
    pass
def G(user, host: str, port: int = 1):
    pass
def H(user, host, port):
    pass`,
		"javascript": `function F(host: string, port: number, retries: number, user: string, a: number, b: number) {}
function G(user: string, host: string, port: number) {}
function H(user: string, host: number, port: number) {}`,
		"kotlin": `fun F(host: String, port: Int, retries: Int, user: String, a: Int, b: Int) {}
fun G(user: String, host: String, port: Int = 1) {}
fun H(user: String, host: Int, port: Int) {}`,
		"java": `class A {
void F(String host, int port, int retries, String user, int a, int b) {}
void G(String user, final String host, int port) {}
void H(String user, int host, int port) {}
}`,
	} {
		t.Run(language, func(t *testing.T) {
			all := signatures(t, language, code)
			require.Len(t, all, 3)
			got := Group(all[0], all)
			require.NotNil(t, got)
			assert.Equal(t, parameterObject, got.Type)
			assert.Equal(t, []string{"host", "port", "user"}, got.Parameters)
			assert.Equal(t, "Put host, port and user in one object.", got.Message)
			require.Len(t, got.Related, 1, "the types of H are others")
			assert.Equal(t, all[1].Line, got.Related[0].Line)
			assert.Regexp(t, `^They also go together to G\. It leaves F with 4 parameters\.$`, got.Reason)

			assert.Nil(t, Group(all[0], all[:1]), "nothing goes together")
		})
	}
}

func TestGroup_NamesWithAWordInCommon(t *testing.T) {
	find := func(parameters string) []string {
		all := signatures(t, "python", "def F("+parameters+"):\n    pass")
		if got := Group(all[0], all); got != nil {
			assert.Empty(t, got.Related)
			return got.Parameters
		}
		return nil
	}
	assert.Equal(t, []string{"start_x", "start_y", "start_time"}, find("start_x, start_y, a, start_time, b, c"))
	assert.Equal(t, []string{"maxWidth", "minWidth", "width"}, find("maxWidth, a, minWidth, b, width, c"))
	assert.Nil(t, find("start_x, start_y, a, b, c, d"), "two are not worth an object")
	assert.Nil(t, find("start, restart, starting, a, b, c"), "no word in common")

	all := signatures(t, "python", "def F(start_x, start_y, a, start_time, b, c):\n    pass")
	got := Group(all[0], all)
	assert.Equal(t, `Their names all have "start" in them. It leaves F with 4 parameters.`, got.Reason)
}

// These are in every signature, and belong in no object.
func TestGroup_LeavesOutContextAndSelf(t *testing.T) {
	all := signatures(t, "go", "package p\nfunc F(ctx context.Context, a, b, c, d, e int) {}\nfunc G(ctx context.Context, a, b int) {}")
	assert.Nil(t, Group(all[0], all))
	all = signatures(t, "python", "def F(self, a, b, c, d, e):\n    pass\ndef G(self, a, b):\n    pass")
	assert.Nil(t, Group(all[0], all))
}
