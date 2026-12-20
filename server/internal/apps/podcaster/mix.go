package podcaster

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os/exec"
	"strconv"
	"strings"
)

// The mixed file is made with two small command line tools from the server
// image: opusdec (opus-tools) decodes every track to PCM, the server adds
// the tracks up and lame encodes the sum as MP3. Nothing is decoded into
// memory or onto disk as a whole, so long recordings need little of both.

// ErrMixUnavailable is returned when opusdec or lame is not installed.
var ErrMixUnavailable = errors.New("podcaster: opusdec or lame is not installed")

// mixTools returns the paths of opusdec and lame.
func mixTools() (opusdec, lame string, err error) {
	if opusdec, err = exec.LookPath("opusdec"); err != nil {
		return "", "", ErrMixUnavailable
	}
	if lame, err = exec.LookPath("lame"); err != nil {
		return "", "", ErrMixUnavailable
	}
	return opusdec, lame, nil
}

// mixBitrate is the MP3 bit rate in kbit/s.
func mixBitrate(channels int) int {
	if channels == 2 {
		return 160
	}
	return 96
}

// softClip limits a sample to [-1, 1]: linear up to 0.9, then a smooth
// curve, so that several loud speakers at once do not clip hard.
func softClip(x float64) float64 {
	const knee = 0.9
	a := math.Abs(x)
	if a <= knee {
		return x
	}
	y := knee + (1-knee)*math.Tanh((a-knee)/(1-knee))
	return math.Copysign(y, x)
}

type stderrBuf struct{ strings.Builder }

func (b *stderrBuf) Write(p []byte) (int, error) {
	if b.Len() < 4096 {
		b.Builder.Write(p[:min(len(p), 4096-b.Len())])
	}
	return len(p), nil
}

// mix decodes the tracks, adds them up and writes an MP3 file to out.
func mix(ctx context.Context, tracks []string, channels int, out string) (err error) {
	opusdec, lame, err := mixTools()
	if err != nil {
		return err
	}
	if len(tracks) == 0 {
		return errors.New("podcaster: nothing to mix")
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	mode := "m"
	if channels == 2 {
		mode = "j"
	}
	enc := exec.CommandContext(ctx, lame, "--quiet", "-r", "-s", "48", "--bitwidth", "16", "--signed", "--little-endian",
		"-m", mode, "--cbr", "-b", strconv.Itoa(mixBitrate(channels)), "-", out)
	encErr := &stderrBuf{}
	enc.Stderr = encErr
	encIn, err := enc.StdinPipe()
	if err != nil {
		return err
	}
	if err := enc.Start(); err != nil {
		return err
	}

	type decoder struct {
		cmd  *exec.Cmd
		r    *bufio.Reader
		errs *stderrBuf
		done bool
	}
	decs := make([]*decoder, 0, len(tracks))
	encWaited := false
	defer func() {
		// On errors: stop all processes and reap them.
		cancel()
		for _, d := range decs {
			_ = d.cmd.Wait()
		}
		if !encWaited {
			_ = encIn.Close()
			_ = enc.Wait()
		}
	}()
	for _, path := range tracks {
		args := []string{"--quiet", "--rate", "48000", "--float"}
		if channels == 2 {
			args = append(args, "--force-stereo")
		}
		cmd := exec.CommandContext(ctx, opusdec, append(args, path, "-")...)
		errs := &stderrBuf{}
		cmd.Stderr = errs
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			return err
		}
		if err := cmd.Start(); err != nil {
			return err
		}
		decs = append(decs, &decoder{cmd: cmd, r: bufio.NewReaderSize(stdout, 64<<10), errs: errs})
	}

	n := frameSamples * channels
	in := make([]byte, n*4)
	sum := make([]float64, n)
	outBuf := make([]byte, n*2)
	w := bufio.NewWriterSize(encIn, 64<<10)
	for {
		clear(sum)
		live := 0
		for _, d := range decs {
			if d.done {
				continue
			}
			got, err := io.ReadFull(d.r, in)
			if err != nil {
				d.done = true
				if !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
					return err
				}
			}
			if got > 0 {
				live++
			}
			for i := 0; i+4 <= got; i += 4 {
				sum[i/4] += float64(math.Float32frombits(binary.LittleEndian.Uint32(in[i:])))
			}
		}
		if live == 0 {
			break
		}
		for i, v := range sum {
			binary.LittleEndian.PutUint16(outBuf[i*2:], uint16(int16(math.Round(softClip(v)*32767))))
		}
		if _, err := w.Write(outBuf); err != nil {
			return fmt.Errorf("lame: %w (%s)", err, strings.TrimSpace(encErr.String()))
		}
	}
	for _, d := range decs {
		if err := d.cmd.Wait(); err != nil {
			return fmt.Errorf("opusdec: %w (%s)", err, strings.TrimSpace(d.errs.String()))
		}
	}
	decs = nil
	if err := w.Flush(); err != nil {
		return err
	}
	if err := encIn.Close(); err != nil {
		return err
	}
	encWaited = true
	if err := enc.Wait(); err != nil {
		return fmt.Errorf("lame: %w (%s)", err, strings.TrimSpace(encErr.String()))
	}
	return nil
}
