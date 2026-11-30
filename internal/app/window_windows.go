//go:build windows

package app

import (
	"errors"
	"fmt"

	webview "github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/webviewloader"
)

// runWindow creates the window this process owns and pumps its message loop
// until the user closes it. WebView2Loader.dll travels inside the binary (the
// webviewloader package embeds it per architecture and loads it from memory),
// so nothing has to sit next to the exe.
func runWindow(url, size string) error {
	version, err := webviewloader.GetInstalledVersion()
	if err != nil {
		return fmt.Errorf("检测 WebView2 运行时出错：%w", err)
	}
	if version == "" {
		return errors.New("这台机器上没有 WebView2 运行时。\n\n" +
			"Windows 11 和更新过的 Windows 10 自带它；如果没有，装一次就好：\n" +
			"https://developer.microsoft.com/microsoft-edge/webview2/")
	}

	w, h := parseSize(size)
	w, h = fitToScreen(w, h)
	wv := webview.NewWithOptions(webview.WebViewOptions{
		Debug:     false,
		AutoFocus: true,
		DataPath:  dataDir(),
		WindowOptions: webview.WindowOptions{
			Title:  windowTitle,
			Width:  w,
			Height: h,
			IconId: 1, // the icon group rsrc wrote into rsrc_windows_*.syso
			Center: true,
		},
	})
	if wv == nil {
		return errors.New("窗口创建失败：WebView2 控件没有初始化成功")
	}
	defer wv.Destroy()

	wv.Navigate(url)
	// Run blocks until the window is closed, which is exactly how long the
	// local server should stay alive.
	wv.Run()
	return nil
}
