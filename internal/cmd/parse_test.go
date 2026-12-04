package cmd

import (
	"reflect"
	"testing"
)

// The texts below are copied from the answers of Roomve MCP (mcp/app/server.py of Roomve Workspace): if the
// server changes them, these tests say which command breaks.

func TestUploadURL(t *testing.T) {
	text := "Upload the file with:\n  curl -fsS -T path/to/local-file https://workspace.roomve.it/api/v1/u/abc?sig=1\n" +
		"It will be saved in project Vespera as a.png (if the name is taken, the new file gets a number)."
	if u, err := uploadURL(text); err != nil || u != "https://workspace.roomve.it/api/v1/u/abc?sig=1" {
		t.Fatalf("got %q %v", u, err)
	}
	quoted := "  curl -fsS -T path/to/local-file 'https://x/mcp/u/1/2/s/a%20b&c.png'\n"
	if u, _ := uploadURL(quoted); u != "https://x/mcp/u/1/2/s/a%20b&c.png" {
		t.Fatalf("quoted: %q", u)
	}
	if _, err := uploadURL("Error"); err == nil {
		t.Fatal("no URL must be an error")
	}
}

func TestDownloadURL(t *testing.T) {
	text := "images/hero.png · image · 512 KB\nurl (valid 7 days): https://workspace.roomve.it/mcp/f/3/99/sig/images/hero.png\n" +
		"save: curl -fsSL https://workspace.roomve.it/mcp/f/3/99/sig/images/hero.png -o hero.png"
	if u, err := downloadURL(text); err != nil || u != "https://workspace.roomve.it/mcp/f/3/99/sig/images/hero.png" {
		t.Fatalf("got %q %v", u, err)
	}
}

func TestCopiedPaths(t *testing.T) {
	text := "Copied 2 files (1.5 MB) from project Vespera into the account's space:\n" +
		"- wr-downloads/1/Art/a.png (1.4 MB)\n- wr-downloads/1/Art/sub dir/b.txt (0 KB)\n" +
		"Temporary space: 2 MB of 5.00 GB used (2 files; each is deleted 7 days after it was written)."
	want := []string{"wr-downloads/1/Art/a.png", "wr-downloads/1/Art/sub dir/b.txt"}
	if got := copiedPaths(text); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q", got)
	}
	gb := "- big.zip (1.25 GB)"
	if got := copiedPaths(gb); len(got) != 1 || got[0] != "big.zip" {
		t.Fatalf("GB: %q", got)
	}
}

func TestImageOutputs(t *testing.T) {
	text := "Job #12: 2 image(s) with gemini-3.1-flash-image (1K, 1:1). Previews below are downscaled; ...:\n" +
		"- images/forge.png (1024x1024, 1.2 MB)\n  https://workspace.roomve.it/mcp/f/3/9/s/images/forge.png\n" +
		"- images/forge-2.png (1024x1024, 1.1 MB)\n  https://workspace.roomve.it/mcp/f/3/9/s/images/forge-2.png\n" +
		"Gemini cost: $0.08"
	m := imageOutRE.FindAllStringSubmatch(text, -1)
	if len(m) != 2 || m[1][1] != "images/forge-2.png" || m[1][2] != "https://workspace.roomve.it/mcp/f/3/9/s/images/forge-2.png" {
		t.Fatalf("got %q", m)
	}
}

func TestTaskText(t *testing.T) {
	text := "Decisioni su mestieri\nid 104 · in progress · project Vespera · https://x/tasks/104\n" +
		"Written by Nichita on 2026-11-30\nAssignee: Nichita (@riftbane)\n\nDescription:\n- [ ] one\n\n- [x] two\n\n" +
		"Comments (1):\n--- Nichita (@riftbane), 2026-12-01, comment id 5\nok"
	if m := titleLineRE.FindStringSubmatch(text); m == nil || m[1] != "Decisioni su mestieri" {
		t.Fatalf("title %q", m)
	}
	if m := descriptionRE.FindStringSubmatch(text); m == nil || m[1] != "- [ ] one\n\n- [x] two" {
		t.Fatalf("description %q", m)
	}
	empty := "T\nid 1 · to do · project P · u\nWritten by A on d\n\nDescription:\n(empty)\n\nNo comments."
	if m := descriptionRE.FindStringSubmatch(empty); m == nil || m[1] != "(empty)" {
		t.Fatalf("empty %q", m)
	}
}

func TestWikiText(t *testing.T) {
	text := "World\npage id 7 · version 12 · at the top of the wiki · https://x\nWritten by A d; changed by A d\n\n" +
		"Text:\n# World\n\n{{image 3}}\n\nImages (keep their {{image …}} lines when you change the text):\n- {{image 3}} map.png"
	if m := wikiVersionRE.FindStringSubmatch(text); m == nil || m[1] != "12" {
		t.Fatalf("version %q", m)
	}
	if m := wikiTextRE.FindStringSubmatch(text); m == nil || m[1] != "# World\n\n{{image 3}}" {
		t.Fatalf("text %q", m)
	}
	plain := "W\npage id 7 · version 1 · at the top of the wiki · u\nx\n\nText:\nhello"
	if m := wikiTextRE.FindStringSubmatch(plain); m == nil || m[1] != "hello" {
		t.Fatalf("plain %q", m)
	}
}

func TestAccountName(t *testing.T) {
	if n := accountName("Account: riftbane\nTemporary space: 0 KB"); n != "riftbane" {
		t.Fatal(n)
	}
}

func TestDestPath(t *testing.T) {
	for _, c := range [][3]string{{"", "a/b.png", "b.png"}, {"Art/", "b.png", "Art/b.png"}, {"Art/x.png", "b.png", "Art/x.png"}} {
		if got := destPath(c[0], c[1]); got != c[2] {
			t.Fatalf("%v: %s", c, got)
		}
	}
}
