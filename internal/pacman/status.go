package pacman

type Status string

const (
	Available  Status = "-"
	Installed  Status = "installed"
	Update     Status = "update"
	LocalNewer Status = "local newer"
	Different  Status = "different"
	Orphan     Status = "unneeded"
	Unknown    Status = "unknown"
)

func (s Status) IsInstalled() bool {
	switch s {
	case Installed, Update, LocalNewer, Different, Orphan:
		return true
	}
	return false
}
func (s Status) CanInstall() bool { return s == Available || s == Update }
