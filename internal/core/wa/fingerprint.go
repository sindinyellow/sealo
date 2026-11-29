package wa

import (
	"sync"

	"go.mau.fi/whatsmeow/proto/waCompanionReg"
	"go.mau.fi/whatsmeow/proto/waWa6"
	"go.mau.fi/whatsmeow/store"
)

const (
	// DefaultBrowserUserAgent mimics a modern Windows Chrome desktop browser for WebSocket and media handshakes.
	DefaultBrowserUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	// DefaultBrowserAcceptLang sets a standard browser Accept-Language header instead of omitting it like Go's default HTTP client.
	DefaultBrowserAcceptLang = "en-US,en;q=0.9"
)

var fingerprintOnce sync.Once

// ConfigureBrowserFingerprint configures whatsmeow's companion device metadata once per process
// so paired devices appear as standard Chrome on Windows rather than custom/unknown SCRM clients.
func ConfigureBrowserFingerprint() {
	fingerprintOnce.Do(applyBrowserFingerprint)
}

func applyBrowserFingerprint() {
	store.SetOSInfo("Windows", [3]uint32{10, 0, 0})
	store.DeviceProps.PlatformType = waCompanionReg.DeviceProps_CHROME.Enum()
	if store.BaseClientPayload.WebInfo == nil {
		store.BaseClientPayload.WebInfo = &waWa6.ClientPayload_WebInfo{}
	}
	store.BaseClientPayload.WebInfo.WebSubPlatform = waWa6.ClientPayload_WebInfo_WEB_BROWSER.Enum()
}
