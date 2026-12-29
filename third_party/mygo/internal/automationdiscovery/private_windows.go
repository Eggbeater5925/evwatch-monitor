package automationdiscovery

import (
	"os"
	"syscall"
	"unsafe"
)

// Check the ACL inherited from LocalAppData, including grants inherited
// by the records and sockets. Never change an existing directory's ACL.
func private(dir string, _ os.FileInfo) bool {
	path, err := syscall.UTF16PtrFromString(dir)
	if err != nil {
		return false
	}
	token, err := syscall.OpenCurrentProcessToken()
	if err != nil {
		return false
	}
	defer token.Close()
	user, err := token.GetTokenUser()
	if err != nil {
		return false
	}
	uid, err := user.User.Sid.String()
	if err != nil {
		return false
	}
	trusted := func(sid *syscall.SID) bool {
		id, err := sid.String()
		// LocalSystem and Administrators normally have access to the profile.
		return err == nil && (id == uid || id == "S-1-5-18" || id == "S-1-5-32-544")
	}

	advapi := syscall.NewLazyDLL("advapi32.dll")
	var descriptor syscall.Handle
	var owner *syscall.SID
	var acl *struct{ revision, size, count, reserved uint16 }
	const fileObject, ownerInfo, daclInfo = 1, 1, 4
	rc, _, _ := advapi.NewProc("GetNamedSecurityInfoW").Call(
		uintptr(unsafe.Pointer(path)), fileObject, ownerInfo|daclInfo,
		uintptr(unsafe.Pointer(&owner)), 0, uintptr(unsafe.Pointer(&acl)), 0, uintptr(unsafe.Pointer(&descriptor)))
	if rc != 0 {
		return false
	}
	defer syscall.LocalFree(descriptor)
	if owner == nil || !trusted(owner) || acl == nil {
		return false
	}
	getAce := advapi.NewProc("GetAce")
	for i := range acl.count {
		// ACCESS_ALLOWED_ACE has a variable-length SID after its mask.
		var ace *struct {
			kind, flags byte
			size        uint16
			mask, sid   uint32
		}
		ok, _, _ := getAce.Call(uintptr(unsafe.Pointer(acl)), uintptr(i), uintptr(unsafe.Pointer(&ace)))
		if ok == 0 || ace == nil {
			return false
		}
		const allow, deny = 0, 1
		if ace.kind != deny && (ace.kind != allow || !trusted((*syscall.SID)(unsafe.Pointer(&ace.sid)))) {
			return false
		}
	}
	return true
}
