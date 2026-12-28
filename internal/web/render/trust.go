package render

// SettingsTrustData feeds Settings › Trust: what the owner trusts and, for each
// shared link, what its guests trust.
type SettingsTrustData struct {
	Page
	SettingsNav SettingsNav
	Owner       []TrustRow
	SharedLinks []TrustLink
	Error       string
}

type TrustLink struct {
	ID        string
	Name      string
	ExpiresAt string
	Rows      []TrustRow
}

// TrustRow is one yes. URL is empty when what it is for no longer exists.
type TrustRow struct {
	Guest string
	Key   string
	Kind  string
	Name  string
	URL   string
	Since string
}

func (r TrustRow) Label() string {
	switch r.Kind {
	case "assistant":
		return "Assistant"
	case "trigger":
		return "Global trigger"
	}
	return "Project"
}

func (r TrustRow) Icon() string {
	switch r.Kind {
	case "assistant":
		return "ti-sparkles"
	case "trigger":
		return "ti-bolt"
	}
	return "ti-folder"
}
