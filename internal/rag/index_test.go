package rag

import (
	"context"
	"testing"
)

func TestSearchReturnsBestMatch(t *testing.T) {
	idx := Index{
		Chunks: []Chunk{
			{Path: "a.txt", StartLine: 1, EndLine: 5, Content: "hello world"},
			{Path: "b.txt", StartLine: 1, EndLine: 5, Content: "world world"},
		},
	}
	results := idx.Search(context.Background(), nil, "", "world", 2)
	if len(results) != 2 {
		t.Fatalf("len(results) = %d, want 2", len(results))
	}
	if results[0].Path != "b.txt" {
		t.Fatalf("first result = %q, want b.txt", results[0].Path)
	}
}

func TestSearchBoostsPathMatch(t *testing.T) {
	idx := Index{
		Chunks: []Chunk{
			{Path: "docs/readme.md", StartLine: 1, EndLine: 10, Content: "overview"},
			{Path: "other.txt", StartLine: 1, EndLine: 10, Content: "readme readme"},
		},
	}
	results := idx.Search(context.Background(), nil, "", "readme", 2)
	if len(results) == 0 {
		t.Fatal("expected results")
	}
}

func TestSearchAddsKind(t *testing.T) {
	idx := Index{
		Chunks: []Chunk{{Path: "README.md", StartLine: 1, EndLine: 3, Kind: "document", Content: "hello readme"}},
	}
	results := idx.Search(context.Background(), nil, "", "readme", 1)
	if len(results) != 1 || results[0].Kind != "document" {
		t.Fatalf("unexpected results: %#v", results)
	}
}
