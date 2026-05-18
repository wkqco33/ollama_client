package apperrors

import "testing"

func TestExitCode(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want int
	}{
		{
			name: "usage",
			err:  New(KindUsage, "test", "usage error", nil),
			want: 2,
		},
		{
			name: "config",
			err:  New(KindConfig, "test", "config error", nil),
			want: 3,
		},
		{
			name: "model",
			err:  New(KindModel, "test", "model error", nil),
			want: 5,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := ExitCode(tc.err); got != tc.want {
				t.Fatalf("ExitCode() = %d, want %d", got, tc.want)
			}
		})
	}
}
