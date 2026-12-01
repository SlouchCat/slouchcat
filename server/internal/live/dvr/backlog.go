package dvr

// Backlog is the bytes in the write queues of the running writers: the overview of the
// administration shows it as the memory of the recordings (LA-01, LiveResources.recordingBytes).
// A sum only, no recording or channel.
func (r *Recorder) Backlog() int64 {
	r.mu.Lock()
	ws := make([]*Writer, 0, len(r.writers))
	for _, w := range r.writers {
		ws = append(ws, w)
	}
	r.mu.Unlock()
	var n int64
	for _, w := range ws {
		n += w.q.size()
	}
	return n
}
