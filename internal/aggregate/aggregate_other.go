//go:build !windows

package aggregate

// Gather はWindows以外では集約を行わず、そのまま処理を続けさせる。
// scope は同じ設定で同時起動されたプロセスを識別するためのキー。
func Gather(scope string, paths []string) ([]string, bool) {
	return paths, true
}
