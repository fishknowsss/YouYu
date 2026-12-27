package delta

import (
	"context"
	"encoding/binary"
	"io"
)

// Align old and new ranges before encoding byte differences. A relocated
// address usually changes only a couple bytes in an otherwise identical run.
func encodeAdd(ctx context.Context, w io.Writer, base, next []byte) error {
	table, err := indexBlocks(ctx, base, 4)
	if err != nil {
		return err
	}
	var prev, count int
	var buf [2 * binary.MaxVarintLen64]byte
	diff := make([]byte, 0, 2*replayBlock+binary.MaxVarintLen64)
	emit := func(chunk []byte, pos int) error {
		if len(chunk) == 0 {
			return nil
		}
		tag := uint64(len(chunk)) << 1
		if pos >= 0 {
			tag++
		}
		n := binary.PutUvarint(buf[:], tag)
		if pos >= 0 {
			n += binary.PutVarint(buf[n:], int64(pos-prev))
			prev = pos + len(chunk)
		}
		if _, err := w.Write(buf[:n]); err != nil {
			return err
		}
		count++
		if pos < 0 {
			_, err := w.Write(chunk)
			return err
		}
		for len(chunk) > 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
			n := min(replayBlock, len(chunk))
			old := base[pos : pos+n]
			diff = diff[:0]
			run := 0
			for i, b := range chunk[:n] {
				if d := b - old[i]; d != 0 {
					diff = binary.AppendUvarint(diff, uint64(i-run))
					diff = append(diff, d)
					run = i + 1
				}
			}
			if run < n {
				diff = binary.AppendUvarint(diff, uint64(n-run))
			}
			if _, err := w.Write(diff); err != nil {
				return err
			}
			chunk = chunk[n:]
			pos += n
		}
		return nil
	}
	last, start, anchorEnd, checkAt := 0, 0, 0, 0
	for i := 0; i <= len(next)-8 && count < maxCommands-3; {
		if i >= checkAt {
			if err := ctx.Err(); err != nil {
				return err
			}
			checkAt = i + 1<<16
		}
		ref := start + i - last
		if ref < len(base) && next[i] == base[ref] {
			i += prefix(next[i:], base[ref:])
			continue
		}
		hits := table[hashBlock(next[i:])]
		pos, n := 0, 0
		for _, k := range hits {
			if size := prefix(base[k:], next[i:]); size > n {
				pos, n = int(k), size
			}
		}
		if n < 8 {
			i++
			continue
		}
		if ref+n <= len(base) && mismatches(next[i:i+n], base[ref:ref+n]) < 6 {
			i += n
			continue
		}
		// Do not rescan a previously accepted anchor when extending backwards.
		f, b := alignGap(next[last:i], base[start:], base[max(0, pos-(i-anchorEnd)):pos])
		if err := emit(next[last:last+f], start); err != nil {
			return err
		}
		if err := emit(next[last+f:i-b], -1); err != nil {
			return err
		}
		last, start = i-b, pos-b
		i += n
		anchorEnd = i
	}
	f, _ := alignGap(next[last:], base[start:], nil)
	if err := emit(next[last:last+f], start); err != nil {
		return err
	}
	return emit(next[last+f:], -1)
}

func mismatches(a, b []byte) int {
	n := 0
	for i, v := range a {
		if v != b[i] {
			n++
		}
	}
	return n
}

// Each byte can align to the preceding or following old range. Reward
// equal bytes, penalize changes, and store unmatched inserts literally.
func alignGap(data, left, right []byte) (front, back int) {
	score, best := 0, 0
	for i, v := range data[:min(len(data), len(left))] {
		if v == left[i] {
			score++
		} else {
			score--
		}
		if score > best {
			best = score
			front = i + 1
		}
	}
	score, best = 0, 0
	for i := 1; i <= min(len(data), len(right)); i++ {
		if data[len(data)-i] == right[len(right)-i] {
			score++
		} else {
			score--
		}
		if score > best {
			best = score
			back = i
		}
	}
	if front+back > len(data) {
		best, score = 0, 0
		split := len(data) - back
		for i := split; i < front; i++ {
			if data[i] == left[i] {
				score++
			}
			if data[i] == right[len(right)-len(data)+i] {
				score--
			}
			if score > best {
				best = score
				split = i + 1
			}
		}
		front, back = split, len(data)-split
	}
	return
}
