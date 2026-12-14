package redact

import "testing"

func TestStringKeepsAuthHint(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "MySQL 1045 的 using password 提示不是敏感值",
			in:   "ERROR 1045 (28000): Access denied for user 'root'@'127.0.0.1' (using password: YES)",
			want: "ERROR 1045 (28000): Access denied for user 'root'@'127.0.0.1' (using password: YES)",
		},
		{
			name: "未使用密码的提示同样保留",
			in:   "Access denied for user 'root'@'127.0.0.1' (using password: NO)",
			want: "Access denied for user 'root'@'127.0.0.1' (using password: NO)",
		},
		{
			name: "真实密码仍然脱敏",
			in:   "mysql -uroot password=S3cret#2026",
			want: "mysql -uroot password=******",
		},
		{
			name: "URL 中的密码仍然脱敏",
			in:   "dsn mysql://root:S3cret@127.0.0.1:3306/db",
			want: "dsn mysql://root:******@127.0.0.1:3306/db",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := String(tc.in); got != tc.want {
				t.Fatalf("期望 %q，实际 %q", tc.want, got)
			}
		})
	}
}
