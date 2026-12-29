package plugin

import (
	"os"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// os.Stat on Windows synthesizes 0666 for every writable file, including
// private files. Inspect the actual ACL on the temporary fixture, read-only.
// A missing/null ACL, grants to other users or an unrecognized ACE fail closed.
func assertEmbyPrivateFile(t *testing.T, path string) {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		t.Fatal("missing regular Emby secret file")
	}
	me, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	trusted := func(s *windows.SID) bool {
		return s != nil && (s.Equals(me.User.Sid) || s.IsWellKnown(windows.WinLocalSystemSid) || s.IsWellKnown(windows.WinBuiltinAdministratorsSid))
	}
	if owner, _, err := sd.Owner(); err != nil || !trusted(owner) {
		t.Fatal("untrusted owner of Emby secret file")
	}
	acl, _, err := sd.DACL()
	if err != nil || acl == nil {
		t.Fatal("missing DACL on Emby secret file")
	}
	var granted windows.ACCESS_MASK
	for i := uint32(0); i < uint32(acl.AceCount); i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(acl, i, &ace); err != nil {
			t.Fatal(err)
		}
		if ace.Header.AceFlags&windows.INHERIT_ONLY_ACE != 0 || ace.Header.AceType == windows.ACCESS_DENIED_ACE_TYPE {
			continue
		}
		if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE {
			t.Fatal("unexpected access rule on Emby secret file")
		}
		sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
		if !trusted(sid) {
			t.Fatal("Emby secret file grants access outside the current user and system administrators")
		}
		if sid.Equals(me.User.Sid) {
			granted |= ace.Mask
		}
	}
	const rw = windows.FILE_READ_DATA | windows.FILE_WRITE_DATA
	if granted&rw != rw {
		t.Fatal("Emby secret file lacks user read/write access")
	}
}
