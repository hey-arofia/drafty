package breeze

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  map[string]string
	}{
		{
			name:  "spaces around equals",
			input: "  APP_ENV   =   production  \n",
			want:  map[string]string{"APP_ENV": "production"},
		},
		{
			name:  "empty values",
			input: "EMPTY =\nQUOTED = \"\"\n",
			want:  map[string]string{"EMPTY": "", "QUOTED": ""},
		},
		{
			name: "comments and blank lines",
			input: "# comment\n\n" +
				"FIRST = one # inline comment\n" +
				"SECOND = \"two # is data\" # trailing comment\n" +
				"THIRD = literal#hash\n",
			want: map[string]string{
				"FIRST":  "one",
				"SECOND": "two # is data",
				"THIRD":  "literal#hash",
			},
		},
		{
			name: "multiline quoted value",
			input: "MESSAGE = \"first line\n" +
				"  second line\n" +
				"third line\" # trailing comment\nNEXT = value\n",
			want: map[string]string{
				"MESSAGE": "first line\n  second line\nthird line",
				"NEXT":    "value",
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := Parse(strings.NewReader(test.input))
			if err != nil {
				t.Fatalf("Parse returned an error: %v", err)
			}
			if !reflect.DeepEqual(got, test.want) {
				t.Fatalf("Parse() = %#v, want %#v", got, test.want)
			}
		})
	}
}

func TestParseRejectsMalformedValues(t *testing.T) {
	for _, input := range []string{
		"NO_SEPARATOR\n",
		"= no key\n",
		"APP_ENV = \"unterminated\n",
		"APP_ENV = \"value\" trailing\n",
	} {
		if _, err := Parse(strings.NewReader(input)); err == nil {
			t.Errorf("Parse(%q) succeeded, want an error", input)
		}
	}
}

func TestParseUnescapesQuotedDelimitersAndBackslashes(t *testing.T) {
	input := `QUOTE = "say \"hello\""
PATH = "C:\\tools\\breeze"
`
	values, err := Parse(strings.NewReader(input))
	if err != nil {
		t.Fatalf("Parse returned an error: %v", err)
	}
	if values["QUOTE"] != `say "hello"` {
		t.Fatalf("QUOTE = %q", values["QUOTE"])
	}
	if values["PATH"] != `C:\tools\breeze` {
		t.Fatalf("PATH = %q", values["PATH"])
	}
}

func TestInitCreatesStarterFilesAndDoesNotOverwrite(t *testing.T) {
	t.Chdir(t.TempDir())

	if err := Init(); err != nil {
		t.Fatalf("Init returned an error: %v", err)
	}
	for _, name := range []string{".breeze", ".breeze.schema"} {
		if _, err := os.Stat(name); err != nil {
			t.Fatalf("expected %s to exist: %v", name, err)
		}
	}

	if err := os.WriteFile(".breeze", []byte("KEEP = this\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Init(); err == nil {
		t.Fatal("Init succeeded when starter files already existed")
	}
	data, err := os.ReadFile(".breeze")
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "KEEP = this\n" {
		t.Fatalf("Init overwrote .breeze: %q", data)
	}
}

func TestListMasksValuesInSortedKeyOrder(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".breeze")
	if err := os.WriteFile(path, []byte("ZED = secret-z\nALPHA = secret-a\nEMPTY =\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var output bytes.Buffer
	if err := List(&output, path); err != nil {
		t.Fatalf("List returned an error: %v", err)
	}
	want := "ALPHA = ********\nEMPTY = ********\nZED = ********\n"
	if output.String() != want {
		t.Fatalf("List output = %q, want %q", output.String(), want)
	}
	if strings.Contains(output.String(), "secret-") {
		t.Fatal("List exposed a value instead of masking it")
	}
}
