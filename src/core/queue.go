package core

func PickQueue(items []*VideoItem, selected []int) []*VideoItem {
	queue := make([]*VideoItem, 0, len(items))
	if len(selected) > 0 {
		seen := make(map[int]bool, len(selected))
		for _, idx := range selected {
			if idx < 0 || idx >= len(items) || seen[idx] {
				continue
			}
			seen[idx] = true
			if it := items[idx]; !it.SkipAlways {
				queue = append(queue, it)
			}
		}
		return queue
	}
	for _, it := range items {
		if !it.SkipAlways {
			queue = append(queue, it)
		}
	}
	return queue
}
