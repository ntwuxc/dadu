// Package host provides the native GUI shell used by both the teacher and the
// student executables: WebView2 on windows/386, GTK3 + WebKit2GTK 4.1 on
// Linux. Other platforms get a stub so the server logic remains testable
// everywhere.
package host

// Options configures a shell instance.
type Options struct {
	// URL is the page to navigate to after the window opens.
	URL string
	// Title is the window title.
	Title string
	// Width and Height set the window size before maximizing or entering fullscreen.
	Width, Height int
	// Fullscreen makes the window borderless and monitor-filling.
	Fullscreen bool
	// Maximized starts with the title bar visible when Fullscreen is false.
	Maximized bool
	// TeacherMode enables native file-dialog bindings. Student shells never
	// receive file-system bindings.
	TeacherMode bool
}
