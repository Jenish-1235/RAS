package artifact

import (
	"io"
	"os"
	"strings"
	"testing"
)

func TestABuildIsKeptUnderTheHashOfItsBytes(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	sum, size, err := store.Put(strings.NewReader("hello"), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if sum != "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824" || size != 5 {
		t.Fatalf("sum %s size %d, want the SHA-256 of hello and 5", sum, size)
	}
	if again, _, _ := store.Put(strings.NewReader("hello"), 1<<20); again != sum {
		t.Fatalf("the same bytes got a second name %s", again)
	}
	build, err := store.Open(sum)
	if err != nil {
		t.Fatal(err)
	}
	defer build.Close()
	if got, _ := io.ReadAll(build); string(got) != "hello" || !store.Has(sum) {
		t.Fatalf("read back %q", got)
	}
}

func TestABuildOverTheLimitLeavesNothingBehind(t *testing.T) {
	dir := t.TempDir()
	store, _ := Open(dir)
	if _, _, err := store.Put(strings.NewReader(strings.Repeat("x", 2<<20)), 1<<20); err == nil {
		t.Fatal("a build twice the limit was stored")
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Fatalf("%d files left behind", len(left))
	}
}

func TestANameThatIsNotAHashOpensNothing(t *testing.T) {
	store, _ := Open(t.TempDir())
	for _, name := range []string{"", "../../etc/passwd", "abc", strings.Repeat("z", 64)} {
		if _, err := store.Open(name); err == nil || store.Has(name) {
			t.Fatalf("the store accepted %q as a build name", name)
		}
	}
}
