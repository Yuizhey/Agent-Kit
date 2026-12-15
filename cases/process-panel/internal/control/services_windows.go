package control

import (
	"golang.org/x/sys/windows"
	"syscall"
	"unsafe"
)

func isSystemService(pid int32) (bool, error) {
	manager, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_ENUMERATE_SERVICE)
	if err != nil {
		return false, err
	}
	defer windows.CloseServiceHandle(manager)
	var needed, count uint32
	var buffer []byte
	for {
		var first *byte
		if len(buffer) > 0 {
			first = &buffer[0]
		}
		err = windows.EnumServicesStatusEx(manager, windows.SC_ENUM_PROCESS_INFO, windows.SERVICE_WIN32, windows.SERVICE_STATE_ALL, first, uint32(len(buffer)), &needed, &count, nil, nil)
		if err == nil {
			break
		}
		if err != syscall.ERROR_MORE_DATA {
			return false, err
		}
		if needed <= uint32(len(buffer)) {
			return false, err
		}
		buffer = make([]byte, needed)
	}
	if count == 0 {
		return false, nil
	}
	services := unsafe.Slice((*windows.ENUM_SERVICE_STATUS_PROCESS)(unsafe.Pointer(&buffer[0])), int(count))
	roots := map[int32]bool{}
	for _, service := range services {
		if service.ServiceStatusProcess.ProcessId > 0 {
			roots[int32(service.ServiceStatusProcess.ProcessId)] = true
		}
	}
	return belongsToService(pid, roots)
}
