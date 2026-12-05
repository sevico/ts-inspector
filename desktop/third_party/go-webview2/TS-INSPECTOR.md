# TS Inspector focus fix

This module is based on `github.com/wailsapp/go-webview2@v1.0.22` and retains its upstream license. It backports the focus change from [Wails PR #5568](https://github.com/wailsapp/wails/pull/5568) for the Wails v2 binding.

`Chromium.Focus` skips the request during controller setup or shutdown. A rejected `MoveFocus` call is logged and the Windows message loop continues. The regression test supplies the `E_INVALIDARG` result observed during native file dialog activation and checks that a later request still reaches the controller.

The optional native loader files for arm64, x64, and x86 match the files in the [Microsoft.Web.WebView2 1.0.992.28 SDK](https://www.nuget.org/packages/Microsoft.Web.WebView2/1.0.992.28) byte for byte. Their original distribution terms are in [LICENSE-WebView2-SDK.txt](LICENSE-WebView2-SDK.txt).
