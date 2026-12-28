package rename

func OldName() string { return "old" }

func DisplayName() string { return OldName() }

var DefaultName = OldName()
