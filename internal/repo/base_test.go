package repo

import "testing"

func TestLikePattern_EscapesWildcards(t *testing.T) {
	cases := map[string]string{
		"  Test_01 ": "%test!_01%",
		"利率5%":       "%利率5!%%",
		"a!b%c_d":    "%a!!b!%c!_d%",
		"%":          "%!%%",
		"_":          "%!_%",
	}
	for in, want := range cases {
		if got := LikePattern(in); got != want {
			t.Errorf("LikePattern(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestChunkStrings(t *testing.T) {
	if chunks := ChunkStrings(nil, 2); len(chunks) != 0 {
		t.Fatalf("空切片应返回空分片，实际 %v", chunks)
	}
	chunks := ChunkStrings([]string{"a", "b", "c", "d", "e"}, 2)
	if len(chunks) != 3 || len(chunks[0]) != 2 || len(chunks[1]) != 2 || len(chunks[2]) != 1 {
		t.Fatalf("分片结果异常: %+v", chunks)
	}
}
