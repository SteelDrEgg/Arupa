package files

import (
	"container/heap"
	"io"
	"io/fs"
	"os"
	"sort"
)

// Keep only the first page after the cursor, even for very large directories.
// One extra entry establishes whether a continuation is needed.
type directoryEntries []fs.DirEntry

func (e directoryEntries) Len() int           { return len(e) }
func (e directoryEntries) Less(i, j int) bool { return e[i].Name() > e[j].Name() }
func (e directoryEntries) Swap(i, j int)      { e[i], e[j] = e[j], e[i] }
func (e *directoryEntries) Push(entry any)    { *e = append(*e, entry.(fs.DirEntry)) }
func (e *directoryEntries) Pop() any {
	old := *e
	entry := old[len(old)-1]
	*e = old[:len(old)-1]
	return entry
}

func readDirectory(root *os.Root, name, after string, limit int, reply *Reply) error {
	dir, err := root.OpenFile(name, os.O_RDONLY|nonblockFlag(), 0)
	if err != nil {
		return err
	}
	defer dir.Close()
	page := directoryEntries{}
	for {
		entries, err := dir.ReadDir(256)
		for _, entry := range entries {
			if entry.Name() <= after {
				continue
			}
			if len(page) < limit+1 {
				heap.Push(&page, entry)
			} else if entry.Name() < page[0].Name() {
				page[0] = entry
				heap.Fix(&page, 0)
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
	}
	sort.Slice(page, func(i, j int) bool { return page[i].Name() < page[j].Name() })
	if len(page) > limit {
		page = page[:limit]
		reply.NextAfter = page[limit-1].Name()
	}
	for _, entry := range page {
		info, err := entry.Info()
		if err != nil {
			return err
		}
		reply.Entries = append(reply.Entries, *infoOf(info))
	}
	return nil
}
