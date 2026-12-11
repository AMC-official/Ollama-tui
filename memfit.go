package main

import "fmt"

// --- Can this machine hold the model in memory? ---

// memoryFree is the free memory that can hold a model: RAM, and the free
// memory of the biggest GPU. 0 means "not known".
func memoryFree() (ram, vram int64) {
	s, _ := readSystemStats(cpuTimes{}, true)
	if s.MemTotal > s.MemUsed {
		ram = int64(s.MemTotal - s.MemUsed)
	}
	for _, g := range s.GPUs {
		if g.MemTotal > g.MemUsed {
			if free := int64(g.MemTotal - g.MemUsed); free > vram {
				vram = free
			}
		}
	}
	return ram, vram
}

// memFreeBest picks the bigger of the two numbers: a model loads either in
// RAM or in GPU memory.
func memFreeBest(ram, vram int64) int64 {
	if vram > ram {
		return vram
	}
	return ram
}

// memoryWarning says that a model may not fit in memory. It returns "" when
// the answer is not known or when the model fits. This is advice only: a
// download is never blocked for it, because the numbers are rough and the
// model may still load with a small context.
func memoryWarning(size, ramFree, vramFree int64) string {
	if size <= 0 {
		return ""
	}
	best := memFreeBest(ramFree, vramFree)
	if best <= 0 || size <= best {
		return ""
	}
	return fmt.Sprintf("Memory: %s free here (RAM or GPU), the model is %s. It may not fit in memory.", humanBytes(best), humanBytes(size))
}
