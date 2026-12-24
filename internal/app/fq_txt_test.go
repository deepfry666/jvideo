package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
)

func TestFQImportTXTAndRead(t *testing.T) {
	a, tt := newFQTestApp(t, nil)
	a.switchMode(modeFanqie)
	a.fqSelectRoot(fqRootShelf)
	path := filepath.Join(t.TempDir(), "孤舟.txt")
	if err := os.WriteFile(path, []byte("第一章 夜\n夜雨\n第二章 晨\n晨光"), 0600); err != nil {
		t.Fatal(err)
	}
	old := fqOpenDialogFn
	t.Cleanup(func() { fqOpenDialogFn = old })
	fqOpenDialogFn = func(mygo.OpenDialogOptions) ([]string, error) { return []string{path}, nil }
	tt.Frame()
	if err := tt.Click("导入本地书"); err != nil {
		t.Fatal(err)
	}
	waitFQ(t, a, tt, func() bool { return tt.HasText("孤舟") }, "import TXT")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("孤舟"); err != nil {
		t.Fatal(err)
	}
	waitFQ(t, a, tt, func() bool { return tt.HasText("第二章 晨") }, "local directory")
	if err := tt.Click("第二章 晨"); err != nil {
		t.Fatal(err)
	}
	waitFQ(t, a, tt, func() bool { return a.fq.reader.chapter != nil && tt.HasText("第二章 晨") }, "local chapter")
}
