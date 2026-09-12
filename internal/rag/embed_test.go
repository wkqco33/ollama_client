package rag

import (
	"context"
	"errors"
	"testing"
)

// batchEmbedder는 BatchEmbedder를 함께 구현하는 페이크다.
type batchEmbedder struct {
	fakeEmbedder
	batchCalls   int
	batchVectors [][]float32
	batchErr     error
}

func (b *batchEmbedder) GetEmbeddingsBatch(ctx context.Context, model string, prompts []string) ([][]float32, error) {
	b.batchCalls++
	if b.batchErr != nil {
		return nil, b.batchErr
	}
	return b.batchVectors, nil
}

func TestEmbedContentsUsesBatchWhenAvailable(t *testing.T) {
	embedder := &batchEmbedder{
		batchVectors: [][]float32{{1, 0}, {0, 1}, {1, 1}},
	}

	vectors, err := embedContents(context.Background(), embedder, "m", []string{"a", "b", "c"})
	if err != nil {
		t.Fatalf("embedContents() error = %v", err)
	}
	if len(vectors) != 3 {
		t.Fatalf("벡터 수 = %d, want 3", len(vectors))
	}
	if embedder.batchCalls != 1 {
		t.Errorf("배치 호출 = %d, want 1", embedder.batchCalls)
	}
	if embedder.callCount() != 0 {
		t.Errorf("배치가 가능한데 순차 호출이 %d회 발생했습니다", embedder.callCount())
	}
}

func TestEmbedContentsFallsBackOnBatchError(t *testing.T) {
	embedder := &batchEmbedder{batchErr: errors.New("배치 미지원")}

	vectors, err := embedContents(context.Background(), embedder, "m", []string{"a", "b"})
	if err != nil {
		t.Fatalf("embedContents() error = %v", err)
	}
	if len(vectors) != 2 {
		t.Fatalf("벡터 수 = %d, want 2", len(vectors))
	}
	if embedder.callCount() != 2 {
		t.Errorf("순차 폴백 호출 = %d, want 2", embedder.callCount())
	}
}

func TestEmbedContentsFallsBackOnCountMismatch(t *testing.T) {
	embedder := &batchEmbedder{batchVectors: [][]float32{{1, 0}}}

	vectors, err := embedContents(context.Background(), embedder, "m", []string{"a", "b"})
	if err != nil {
		t.Fatalf("embedContents() error = %v", err)
	}
	if len(vectors) != 2 {
		t.Fatalf("벡터 수 = %d, want 2", len(vectors))
	}
	if embedder.callCount() != 2 {
		t.Errorf("개수 불일치 시 순차 폴백 호출 = %d, want 2", embedder.callCount())
	}
}

func TestEmbedContentsSingleContentSkipsBatch(t *testing.T) {
	embedder := &batchEmbedder{batchVectors: [][]float32{{9, 9}}}

	vectors, err := embedContents(context.Background(), embedder, "m", []string{"only"})
	if err != nil {
		t.Fatalf("embedContents() error = %v", err)
	}
	if len(vectors) != 1 {
		t.Fatalf("벡터 수 = %d, want 1", len(vectors))
	}
	if embedder.batchCalls != 0 {
		t.Errorf("단일 항목에는 배치를 쓰지 않아야 합니다 (호출 %d)", embedder.batchCalls)
	}
}

func TestEmbedContentsEmpty(t *testing.T) {
	vectors, err := embedContents(context.Background(), &fakeEmbedder{}, "m", nil)
	if err != nil {
		t.Fatalf("embedContents() error = %v", err)
	}
	if vectors != nil {
		t.Errorf("빈 입력 결과 = %v, want nil", vectors)
	}
}

func TestEmbedContentsPropagatesSequentialError(t *testing.T) {
	embedder := &fakeEmbedder{vec: func(string, string) ([]float32, error) {
		return nil, errors.New("임베딩 실패")
	}}

	if _, err := embedContents(context.Background(), embedder, "m", []string{"a"}); err == nil {
		t.Fatal("순차 임베딩 실패는 전파되어야 합니다")
	}
}

func TestUpdateUsesBatchEmbedding(t *testing.T) {
	dir := t.TempDir()
	writeLines(t, dir, "big.txt", 80) // 여러 청크가 생기도록 충분히 길게

	embedder := &batchEmbedder{}
	for i := 0; i < 80; i++ {
		embedder.batchVectors = append(embedder.batchVectors, []float32{1, 0})
	}

	idx, err := Build(context.Background(), embedder, "m", dir)
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	if len(idx.Chunks) < 2 {
		t.Fatalf("청크 수 = %d, want 2 이상", len(idx.Chunks))
	}
	if embedder.batchCalls == 0 {
		t.Error("여러 청크를 가진 파일은 배치 임베딩을 사용해야 합니다")
	}
}
