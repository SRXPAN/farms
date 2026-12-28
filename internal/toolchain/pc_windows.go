package toolchain

import (
	"encoding/binary"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const displayClass = `SYSTEM\CurrentControlSet\Control\Class\{4d36e968-e325-11ce-bfc1-08002be10318}`

type memoryStatus struct {
	Length, Load                                                                           uint32
	Total, Available, TotalPage, FreePage, TotalVirtual, AvailableVirtual, ExtendedVirtual uint64
}

func fillPC(pc *PC) {
	v := windows.RtlGetVersion()
	pc.Build = int(v.BuildNumber)
	pc.Windows = "Windows 10"
	if pc.Build >= 22000 {
		pc.Windows = "Windows 11"
	}
	m := memoryStatus{Length: uint32(unsafe.Sizeof(memoryStatus{}))}
	proc := windows.NewLazySystemDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx")
	if ok, _, _ := proc.Call(uintptr(unsafe.Pointer(&m))); ok != 0 {
		pc.RAM = m.Total
	}
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `HARDWARE\DESCRIPTION\System\CentralProcessor\0`, registry.QUERY_VALUE); err == nil {
		name, _, _ := k.GetStringValue("ProcessorNameString")
		pc.CPU = strings.Join(strings.Fields(name), " ")
		_ = k.Close()
	}
	pc.GPUs = append(pc.GPUs, displayCards()...)
}

// The registry knows the real size of the video memory, WMI stops at 4 GB. Cards of the class without memory of their
// own are screens of remote desktops and virtual machines.
func displayCards() []GPU {
	class, err := registry.OpenKey(registry.LOCAL_MACHINE, displayClass, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return nil
	}
	defer class.Close()
	names, _ := class.ReadSubKeyNames(-1)
	var out []GPU
	for _, name := range names {
		k, err := registry.OpenKey(class, name, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		g := GPU{}
		g.Name, _, _ = k.GetStringValue("DriverDesc")
		g.Driver, _, _ = k.GetStringValue("DriverVersion")
		if size, _, err := k.GetIntegerValue("HardwareInformation.qwMemorySize"); err == nil {
			g.VRAM = size
		} else if raw, _, err := k.GetBinaryValue("HardwareInformation.MemorySize"); err == nil && len(raw) == 4 {
			g.VRAM = uint64(binary.LittleEndian.Uint32(raw))
		}
		_ = k.Close()
		if _, encoder := classifyGPUVendor(g.Name); encoder != "" {
			out = append(out, g)
		}
	}
	return out
}
