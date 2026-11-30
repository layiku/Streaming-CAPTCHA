// Package encoder wraps ffmpeg (via os/exec) to encode raw RGBA frames into
// H.264 Annex-B NALUs.  CGO_ENABLED=0 — no C bindings are used.
package encoder

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os/exec"
)

// ErrFFmpegNotFound is returned when ffmpeg is not available in PATH.
var ErrFFmpegNotFound = errors.New("encoder: ffmpeg not found in PATH")

// ffmpegPath is resolved once at package init.
var ffmpegPath string

func init() {
	p, err := exec.LookPath("ffmpeg")
	if err == nil {
		ffmpegPath = p
	}
}

// Available reports whether ffmpeg is available in PATH.
func Available() bool { return ffmpegPath != "" }

// EncodeFrames encodes a batch of raw RGBA frames into H.264 Annex-B chunks.
//
// Each element of frames must be a Width×Height×4 byte slice (RGBA, row-major).
// Returns one Annex-B byte slice per input frame; each slice contains the SPS,
// PPS, and IDR-slice NALUs for that frame (ready to store in a pool file).
func EncodeFrames(frames [][]byte, width, height int, fps float64) ([][]byte, error) {
	if !Available() {
		return nil, ErrFFmpegNotFound
	}
	if len(frames) == 0 {
		return nil, nil
	}

	cmd := exec.Command(ffmpegPath,
		"-f", "rawvideo",
		"-pix_fmt", "rgba",
		"-s", fmt.Sprintf("%dx%d", width, height),
		"-r", fmt.Sprintf("%g", fps),
		"-i", "pipe:0",
		"-c:v", "libx264",
		"-preset", "ultrafast",
		"-tune", "stillimage",
		"-g", "1",            // every frame is a keyframe (IDR)
		"-sc_threshold", "0", // disable scene-cut detection
		"-x264opts", "repeat-headers=1", // SPS+PPS on every IDR frame
		"-an",    // no audio
		"-f", "h264", // raw H.264 Annex-B output
		"pipe:1",
	)

	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("encoder: stdin pipe: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("encoder: start ffmpeg: %w", err)
	}

	// Write all RGBA frames to ffmpeg stdin.
	for i, frame := range frames {
		if _, err := stdin.Write(frame); err != nil {
			_ = stdin.Close()
			_ = cmd.Process.Kill()
			return nil, fmt.Errorf("encoder: writing frame %d: %w", i, err)
		}
	}
	if err := stdin.Close(); err != nil {
		return nil, fmt.Errorf("encoder: closing stdin: %w", err)
	}

	if err := cmd.Wait(); err != nil {
		return nil, fmt.Errorf("encoder: ffmpeg: %w\nstderr: %s", err, errBuf.String())
	}

	return SplitAnnexB(outBuf.Bytes())
}

// EncodeStream starts an ffmpeg process and returns its stdin pipe and the
// running *exec.Cmd.  The caller writes raw RGBA frames to the pipe, closes
// it when done, then calls cmd.Wait().  Stdout of the cmd is set to writer.
// This is used by the producer for memory-efficient streaming encoding.
func EncodeStream(width, height int, fps float64, writer io.Writer) (io.WriteCloser, *exec.Cmd, error) {
	if !Available() {
		return nil, nil, ErrFFmpegNotFound
	}

	cmd := exec.Command(ffmpegPath,
		"-f", "rawvideo",
		"-pix_fmt", "rgba",
		"-s", fmt.Sprintf("%dx%d", width, height),
		"-r", fmt.Sprintf("%g", fps),
		"-i", "pipe:0",
		"-c:v", "libx264",
		"-preset", "ultrafast",
		"-tune", "stillimage",
		"-g", "1",
		"-sc_threshold", "0",
		"-x264opts", "repeat-headers=1",
		"-an",
		"-f", "h264",
		"pipe:1",
	)
	cmd.Stdout = writer

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, nil, fmt.Errorf("encoder: stdin pipe: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, nil, fmt.Errorf("encoder: start ffmpeg: %w", err)
	}
	return stdin, cmd, nil
}

// SplitAnnexB splits a raw H.264 Annex-B bitstream into per-IDR-frame groups.
//
// With -x264opts repeat-headers=1 and -g 1, the stream is structured as:
//
//	[SPS][PPS][IDR] [SPS][PPS][IDR] ...
//
// Each returned slice is a complete access unit in Annex-B format (including
// the leading start codes) suitable for direct storage in a pool file.
func SplitAnnexB(data []byte) ([][]byte, error) {
	type sc struct {
		pos      int // byte offset of start code in data
		naluType int // NALU type = data[naluDataOffset] & 0x1f
	}

	// Scan for all start codes (both 3-byte and 4-byte forms).
	var scs []sc
	for i := 0; i+2 < len(data); {
		if data[i] == 0x00 && data[i+1] == 0x00 {
			if i+3 < len(data) && data[i+2] == 0x00 && data[i+3] == 0x01 {
				// 4-byte start code: 00 00 00 01
				naluByte := i + 4
				if naluByte < len(data) {
					scs = append(scs, sc{pos: i, naluType: int(data[naluByte] & 0x1f)})
				}
				i += 4
				continue
			} else if data[i+2] == 0x01 {
				// 3-byte start code: 00 00 01
				// Check for a leading 0x00 that makes it part of 00 00 00 01.
				naluByte := i + 3
				if naluByte < len(data) {
					pos := i
					if i > 0 && data[i-1] == 0x00 {
						pos = i - 1 // include the extra leading zero
					}
					// Only add if this position wasn't already recorded.
					if len(scs) == 0 || scs[len(scs)-1].pos != pos {
						scs = append(scs, sc{pos: pos, naluType: int(data[naluByte] & 0x1f)})
					}
				}
				i += 3
				continue
			}
		}
		i++
	}

	if len(scs) == 0 {
		return nil, errors.New("encoder: no start codes in ffmpeg output")
	}

	// Determine split strategy: group by SPS if present, else by IDR.
	hasSPS := false
	for _, s := range scs {
		if s.naluType == 7 {
			hasSPS = true
			break
		}
	}

	splitType := 7 // SPS (preferred)
	if !hasSPS {
		splitType = 5 // IDR fallback
	}

	// Build per-frame groups: each group starts at a splitType NALU.
	var result [][]byte
	groupStart := -1

	for j, s := range scs {
		if s.naluType == splitType {
			if groupStart >= 0 {
				result = append(result, data[groupStart:s.pos])
			}
			groupStart = s.pos
		}
		// When splitting by SPS: close the group after the IDR.
		if hasSPS && s.naluType == 5 && groupStart >= 0 {
			end := len(data)
			if j+1 < len(scs) {
				end = scs[j+1].pos
			}
			result = append(result, data[groupStart:end])
			groupStart = -1
		}
	}
	// Flush any trailing group (IDR-only split, or incomplete stream).
	if groupStart >= 0 {
		result = append(result, data[groupStart:])
	}

	if len(result) == 0 {
		return nil, errors.New("encoder: no complete IDR frames in ffmpeg output")
	}
	return result, nil
}
