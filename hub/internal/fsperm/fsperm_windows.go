//go:build windows

package fsperm

import (
	"errors"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Rights that let someone read a file's content or list a folder.
const readRights = windows.FILE_READ_DATA | windows.GENERIC_READ | windows.GENERIC_ALL

const inheritOnly = 0x08 // INHERIT_ONLY_ACE: applies to children only

// Check reports whether only SYSTEM, Administrators, the owner, this
// process's user and service accounts can read path, and names the others.
func Check(path string) (private bool, desc string, err error) {
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return false, "", err
	}
	dacl, _, err := sd.DACL()
	if err != nil && !errors.Is(err, windows.ERROR_OBJECT_NOT_FOUND) {
		return false, "", err
	}
	if dacl == nil {
		return false, "no access list: everyone can read it", nil
	}
	owner, _, _ := sd.Owner()
	var me *windows.SID
	if u, err := windows.GetCurrentProcessToken().GetTokenUser(); err == nil {
		me = u.User.Sid
	}
	var others []string
	for i := uint32(0); i < uint32(dacl.AceCount); i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(dacl, i, &ace); err != nil {
			return false, "", err
		}
		if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE || ace.Header.AceFlags&inheritOnly != 0 || ace.Mask&readRights == 0 {
			continue
		}
		sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
		if allowed(sid, owner, me) {
			continue
		}
		others = append(others, name(sid))
	}
	if len(others) > 0 {
		return false, "also readable by " + strings.Join(others, ", "), nil
	}
	return true, "readable only by the Hub, SYSTEM and Administrators", nil
}

func allowed(sid, owner, me *windows.SID) bool {
	switch {
	case sid.IsWellKnown(windows.WinLocalSystemSid), sid.IsWellKnown(windows.WinBuiltinAdministratorsSid):
		return true
	case owner != nil && sid.Equals(owner), me != nil && sid.Equals(me):
		return true
	}
	// NT SERVICE\<name>: a service's own account, like NT SERVICE\PosternHub.
	return strings.HasPrefix(sid.String(), "S-1-5-80-")
}

func name(sid *windows.SID) string {
	acct, dom, _, err := sid.LookupAccount("")
	if err != nil {
		return sid.String()
	}
	if dom != "" {
		return dom + `\` + acct
	}
	return acct
}

// hubAccount is the Windows install's service account (deploy/install.ps1).
const hubAccount = `NT SERVICE\PosternHub`

// MakePrivate limits path to SYSTEM, Administrators, this process's user
// and, on a machine with the Windows install, the Hub's service account
// (so a key an administrator writes with keygen or rotate-key stays
// readable by the Hub), without inherited entries.
func MakePrivate(path string) error {
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	system, _ := windows.CreateWellKnownSid(windows.WinLocalSystemSid)
	admins, _ := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	sids := []*windows.SID{system, admins, u.User.Sid}
	if hub, _, _, err := windows.LookupSID("", hubAccount); err == nil && !hub.Equals(u.User.Sid) {
		sids = append(sids, hub)
	}
	var entries []windows.EXPLICIT_ACCESS
	for _, s := range sids {
		if s == nil {
			continue
		}
		entries = append(entries, windows.EXPLICIT_ACCESS{
			AccessPermissions: windows.GENERIC_ALL,
			AccessMode:        windows.GRANT_ACCESS,
			Inheritance:       windows.SUB_CONTAINERS_AND_OBJECTS_INHERIT,
			Trustee: windows.TRUSTEE{
				TrusteeForm:  windows.TRUSTEE_IS_SID,
				TrusteeType:  windows.TRUSTEE_IS_UNKNOWN,
				TrusteeValue: windows.TrusteeValueFromSID(s),
			},
		})
	}
	acl, err := windows.ACLFromEntries(entries, nil)
	if err != nil {
		return err
	}
	err = windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil)
	if errors.Is(err, windows.ERROR_NOT_SUPPORTED) || errors.Is(err, windows.ERROR_INVALID_FUNCTION) {
		return nil // a file system without access lists (FAT, some network shares)
	}
	return err
}

// Fix is what makes path private on Windows.
func Fix(path string, dir bool) string {
	return `limit it to SYSTEM, Administrators and the Hub's account: run the Windows installer again, or in an administrator PowerShell: icacls "` +
		path + `" /inheritance:r /grant:r "*S-1-5-18:(OI)(CI)F" "*S-1-5-32-544:(OI)(CI)F" "NT SERVICE\PosternHub:(OI)(CI)M"`
}
