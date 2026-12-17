//go:build windows

package sysmem

import (
	"os"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32DLL              = windows.NewLazySystemDLL("kernel32.dll")
	procSetProcessWorkingSet = kernel32DLL.NewProc("SetProcessWorkingSetSize")
)

func emptyProcessWorkingSet(h windows.Handle) bool {
	if err := procSetProcessWorkingSet.Find(); err != nil {
		return false
	}
	all := ^uintptr(0) // (SIZE_T)-1 instrui o Windows a devolver páginas livres do working set
	r1, _, _ := procSetProcessWorkingSet.Call(uintptr(h), all, all)
	return r1 != 0
}

// TrimProcessTree reduz o working set do launcher e dos processos filhos do
// WebView2 (msedgewebview2.exe) ao descarregar para a bandeja. Zero CGO.
func TrimProcessTree() (int, error) {
	trimmed := 0
	if emptyProcessWorkingSet(windows.CurrentProcess()) {
		trimmed++
	}

	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return trimmed, nil
	}
	defer windows.CloseHandle(snap)

	type procInfo struct {
		pid  uint32
		ppid uint32
		name string
	}
	all := map[uint32]procInfo{}
	children := map[uint32][]uint32{}

	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err := windows.Process32First(snap, &entry); err != nil {
		return trimmed, nil
	}
	for {
		name := windows.UTF16ToString(entry.ExeFile[:])
		all[entry.ProcessID] = procInfo{
			pid:  entry.ProcessID,
			ppid: entry.ParentProcessID,
			name: name,
		}
		children[entry.ParentProcessID] = append(children[entry.ParentProcessID], entry.ProcessID)
		if err := windows.Process32Next(snap, &entry); err != nil {
			break
		}
	}

	selfPID := uint32(os.Getpid())
	queue := []uint32{selfPID}
	seen := map[uint32]bool{selfPID: true}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, child := range children[cur] {
			if seen[child] {
				continue
			}
			seen[child] = true
			queue = append(queue, child)

			info := all[child]
			if !strings.EqualFold(info.name, "msedgewebview2.exe") {
				continue
			}
			h, herr := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.PROCESS_SET_QUOTA, false, child)
			if herr != nil {
				continue
			}
			if emptyProcessWorkingSet(h) {
				trimmed++
			}
			_ = windows.CloseHandle(h)
		}
	}
	return trimmed, nil
}
