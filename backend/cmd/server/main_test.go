package main

import (
	"os"
	"testing"
)

func TestPrepareCUDA(t *testing.T) {
	dir := t.TempDir() + "/cuda"
	t.Setenv("CUDA_CACHE_DISABLE", "1")
	if err := prepareCUDA(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("disabled cache created")
	}
	t.Setenv("CUDA_CACHE_DISABLE", "0")
	if err := prepareCUDA(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir+"/kernel", []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := prepareCUDA(dir); err != nil {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 || entries[0].Name() != "kernel" {
		t.Fatal(entries, err)
	}
	if err := prepareCUDA(dir + "/kernel"); err == nil {
		t.Fatal("accepted regular file")
	}
}
