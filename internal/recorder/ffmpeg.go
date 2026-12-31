package recorder

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/png"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ErrFFmpegUnavailable is returned when ffmpeg cannot be found on the host.
var ErrFFmpegUnavailable = errors.New("ffmpeg is not available on this system")

// FFmpegInfo describes a discovered local ffmpeg binary and its video/audio encoders.
type FFmpegInfo struct {
	Available bool
	Path      string
	Version   string
	Encoders  map[string]bool
	Formats   []string
}

var (
	ffmpegProbeOnce  sync.Once
	ffmpegCached     FFmpegInfo
	reFFmpegVersion  = regexp.MustCompile(`ffmpeg version\s+([^\s]+)`)
	reFFmpegDuration = regexp.MustCompile(`Duration:\s*(\d+):(\d+):(\d+(?:\.\d+)?)`)
)

// ProbeFFmpeg locates ffmpeg via PATH and standard macOS locations, caching
// its version and supported encoder list for the lifetime of the process.
func ProbeFFmpeg() FFmpegInfo {
	ffmpegProbeOnce.Do(func() {
		ffmpegCached = probeFFmpegUncached()
	})
	return ffmpegCached
}

func probeFFmpegUncached() FFmpegInfo {
	binPath := findFFmpegBinary()
	if binPath == "" {
		return FFmpegInfo{Encoders: map[string]bool{}}
	}

	info := FFmpegInfo{
		Available: true,
		Path:      binPath,
		Encoders:  map[string]bool{},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if out, err := exec.CommandContext(ctx, binPath, "-version").CombinedOutput(); err == nil {
		if m := reFFmpegVersion.FindSubmatch(out); len(m) == 2 {
			info.Version = string(m[1])
		}
	}

	if out, err := exec.CommandContext(ctx, binPath, "-hide_banner", "-encoders").Output(); err == nil {
		sc := bufio.NewScanner(bytes.NewReader(out))
		for sc.Scan() {
			fields := strings.Fields(sc.Text())
			if len(fields) < 2 {
				continue
			}
			enc := fields[1]
			switch enc {
			case "libx264", "libx265", "libvpx-vp9", "libwebp", "libwebp_anim", "gif", "aac", "libopus":
				info.Encoders[enc] = true
			}
		}
	}

	formats := make([]string, 0, 4)
	if info.Encoders["libx264"] || info.Encoders["libx265"] {
		formats = append(formats, ExportFormatMP4)
	}
	if info.Encoders["libvpx-vp9"] {
		formats = append(formats, ExportFormatWebM)
	}
	if info.Encoders["gif"] {
		formats = append(formats, ExportFormatGIF)
	}
	if info.Encoders["libwebp"] || info.Encoders["libwebp_anim"] {
		formats = append(formats, ExportFormatWebP)
	}
	info.Formats = formats
	return info
}

func findFFmpegBinary() string {
	if p, err := exec.LookPath("ffmpeg"); err == nil && p != "" {
		return p
	}
	for _, candidate := range []string{"/opt/homebrew/bin/ffmpeg", "/usr/local/bin/ffmpeg"} {
		if st, err := os.Stat(candidate); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
			return candidate
		}
	}
	return ""
}

func enrichCapabilitiesWithFFmpeg(caps Capabilities) Capabilities {
	ff := ProbeFFmpeg()
	caps.FFmpegAvailable = ff.Available
	caps.FFmpegVersion = ff.Version

	seen := map[string]bool{}
	formats := make([]string, 0, 4)
	addFmt := func(f string) {
		if !seen[f] {
			seen[f] = true
			formats = append(formats, f)
		}
	}
	if caps.Supported {
		addFmt(ExportFormatMP4)
	}
	for _, f := range ff.Formats {
		addFmt(f)
	}
	caps.ExportFormats = formats
	return caps
}

// ExportProfile holds normalized, validated export parameters shared by
// EstimateExport and StartExport.
type ExportProfile struct {
	Format          string
	Codec           string
	Quality         string
	CRF             int
	TargetSizeMB    float64
	Resolution      string
	Encoder         string // "ffmpeg" | "videotoolbox"
	OutWidth        int
	OutHeight       int
	FPS             int
	VideoKbps       int
	AudioKbps       int
	HasAudio        bool
	EstimatedBytes  int64
	EstimatedMin    int64
	EstimatedMax    int64
	WebPEncoderName string
}

// EstimateExportForTake calculates calibrated size and bitrate predictions for req.
func EstimateExportForTake(meta TakeMeta, cuts CutsSpec, req ExportRequest, ff FFmpegInfo) (ExportEstimate, error) {
	return EstimateExportForTakeWithMarkers(meta, cuts, nil, req, ff)
}

// EstimateExportForTakeWithMarkers calculates calibrated size and bitrate
// predictions for req while passing recorded markers into EDL compilation.
func EstimateExportForTakeWithMarkers(meta TakeMeta, cuts CutsSpec, markers []Marker, req ExportRequest, ff FFmpegInfo) (ExportEstimate, error) {
	profile, plan, err := ResolveExportProfileWithMarkers(req, meta, cuts, markers, ff)
	if err != nil {
		return ExportEstimate{}, err
	}
	return ExportEstimate{
		EstimatedBytes:    profile.EstimatedBytes,
		EstimatedMinBytes: profile.EstimatedMin,
		EstimatedMaxBytes: profile.EstimatedMax,
		OutWidth:          profile.OutWidth,
		OutHeight:         profile.OutHeight,
		FPS:               profile.FPS,
		DurationMs:        plan.TotalOutMs,
		VideoKbps:         profile.VideoKbps,
		AudioKbps:         profile.AudioKbps,
		Encoder:           profile.Encoder,
		Format:            profile.Format,
		Codec:             profile.Codec,
		RawBytes:          meta.RawBytes,
	}, nil
}

// ResolveExportProfile validates ExportRequest, builds the CompiledEDL with
// resolution scaling, selects the encoder, and computes calibrated bitrates.
func ResolveExportProfile(req ExportRequest, meta TakeMeta, cuts CutsSpec, ff FFmpegInfo) (ExportProfile, CompiledEDL, error) {
	return ResolveExportProfileWithMarkers(req, meta, cuts, nil, ff)
}

// ApplyExportProfile expands a Recorder v2 exportProfile ("studio", "balanced",
// "web", "compact", "tiny", or "custom") onto req without overriding any explicit
// Quality, Resolution, FPS, or CRF values supplied by the caller.
func ApplyExportProfile(req ExportRequest) (ExportRequest, error) {
	out := req
	quality := strings.ToLower(strings.TrimSpace(req.Quality))
	resolution := strings.ToLower(strings.TrimSpace(req.Resolution))
	fps := req.FPS
	crf := req.CRF

	profile := strings.ToLower(strings.TrimSpace(req.ExportProfile))
	switch profile {
	case "":
		return out, nil
	case "studio":
		if quality == "" {
			quality = "high"
		}
	case "balanced":
		if quality == "" {
			quality = "balanced"
		}
	case "web":
		if quality == "" {
			quality = "balanced"
		}
		if resolution == "" {
			resolution = "1080p"
		}
		if fps == 0 {
			fps = 30
		}
	case "compact":
		if quality == "" {
			quality = "custom"
		}
		if crf == 0 && quality == "custom" {
			crf = 26
		}
		if fps == 0 {
			fps = 30
		}
	case "tiny":
		if quality == "" {
			quality = "tiny"
		}
		if fps == 0 {
			fps = 30
		}
	case "custom":
		if quality == "" {
			quality = "custom"
		}
	default:
		return ExportRequest{}, fmt.Errorf("unsupported exportProfile %q (expected studio, balanced, web, compact, tiny, or custom)", req.ExportProfile)
	}
	out.Quality = quality
	out.Resolution = resolution
	out.FPS = fps
	out.CRF = crf
	return out, nil
}

// ResolveExportProfileWithMarkers validates ExportRequest, builds the CompiledEDL
// using recorded markers for PaneOverride resolution, selects the encoder, and
// computes calibrated bitrates.
func ResolveExportProfileWithMarkers(req ExportRequest, meta TakeMeta, cuts CutsSpec, markers []Marker, ff FFmpegInfo) (ExportProfile, CompiledEDL, error) {
	var profileErr error
	req, profileErr = ApplyExportProfile(req)
	if profileErr != nil {
		return ExportProfile{}, CompiledEDL{}, profileErr
	}

	format := strings.ToLower(strings.TrimSpace(req.Format))
	if format == "" {
		format = ExportFormatMP4
	}
	switch format {
	case ExportFormatMP4, ExportFormatWebM, ExportFormatGIF, ExportFormatWebP:
	default:
		return ExportProfile{}, CompiledEDL{}, fmt.Errorf("unsupported export format %q", format)
	}

	codec := strings.ToLower(strings.TrimSpace(req.Codec))
	switch format {
	case ExportFormatMP4:
		if codec == "" {
			codec = ExportCodecH264
		}
		if codec != ExportCodecH264 && codec != ExportCodecHEVC {
			return ExportProfile{}, CompiledEDL{}, fmt.Errorf("unsupported MP4 codec %q", codec)
		}
	case ExportFormatWebM:
		if codec == "" || codec == ExportCodecVP9 {
			codec = ExportCodecVP9
		} else {
			return ExportProfile{}, CompiledEDL{}, fmt.Errorf("unsupported WebM codec %q", codec)
		}
	case ExportFormatGIF:
		codec = ExportCodecGIF
	case ExportFormatWebP:
		codec = ExportCodecWebP
	}

	quality := strings.ToLower(strings.TrimSpace(req.Quality))
	if quality == "" {
		quality = "balanced"
	}
	switch quality {
	case "tiny", "balanced", "standard", "high", "custom", "target_size":
	default:
		return ExportProfile{}, CompiledEDL{}, fmt.Errorf("unsupported export quality %q", quality)
	}

	resolution := strings.ToLower(strings.TrimSpace(req.Resolution))
	if resolution == "" {
		resolution = "original"
	}
	if resolution != "original" && resolution != "source" && resolution != "1080p" && resolution != "720p" {
		return ExportProfile{}, CompiledEDL{}, fmt.Errorf("unsupported export resolution %q", resolution)
	}

	requestedEncoder := strings.ToLower(strings.TrimSpace(req.Encoder))
	if requestedEncoder == "" {
		requestedEncoder = "auto"
	}
	if requestedEncoder != "auto" && requestedEncoder != "ffmpeg" && requestedEncoder != "videotoolbox" {
		return ExportProfile{}, CompiledEDL{}, fmt.Errorf("unsupported export encoder %q", requestedEncoder)
	}

	// Determine whether FFmpeg can handle this format+codec.
	ffmpegSupportsCodec := false
	webpEnc := ""
	if ff.Available {
		switch codec {
		case ExportCodecH264:
			ffmpegSupportsCodec = ff.Encoders["libx264"]
		case ExportCodecHEVC:
			ffmpegSupportsCodec = ff.Encoders["libx265"]
		case ExportCodecVP9:
			ffmpegSupportsCodec = ff.Encoders["libvpx-vp9"]
		case ExportCodecGIF:
			ffmpegSupportsCodec = ff.Encoders["gif"]
		case ExportCodecWebP:
			if ff.Encoders["libwebp_anim"] {
				ffmpegSupportsCodec = true
				webpEnc = "libwebp_anim"
			} else if ff.Encoders["libwebp"] {
				ffmpegSupportsCodec = true
				webpEnc = "libwebp"
			}
		}
	}

	var encoder string
	switch requestedEncoder {
	case "videotoolbox":
		if format != ExportFormatMP4 {
			return ExportProfile{}, CompiledEDL{}, fmt.Errorf("videotoolbox encoder only supports mp4 format, not %q", format)
		}
		encoder = "videotoolbox"
	case "ffmpeg":
		if !ff.Available {
			return ExportProfile{}, CompiledEDL{}, ErrFFmpegUnavailable
		}
		if !ffmpegSupportsCodec {
			return ExportProfile{}, CompiledEDL{}, fmt.Errorf("installed ffmpeg does not include encoder for %s/%s", format, codec)
		}
		encoder = "ffmpeg"
	default: // "auto"
		if ffmpegSupportsCodec {
			encoder = "ffmpeg"
		} else if format == ExportFormatMP4 {
			encoder = "videotoolbox"
		} else if !ff.Available {
			return ExportProfile{}, CompiledEDL{}, fmt.Errorf("%s export requires ffmpeg", format)
		} else {
			return ExportProfile{}, CompiledEDL{}, fmt.Errorf("installed ffmpeg does not support %s export", format)
		}
	}

	// FPS selection.
	fps := req.FPS
	switch format {
	case ExportFormatGIF:
		if fps <= 0 {
			fps = 15
		}
		if fps > 30 {
			fps = 30
		}
		if fps < 5 {
			fps = 5
		}
	case ExportFormatWebP:
		if fps <= 0 {
			fps = 20
		}
		if fps > 30 {
			fps = 30
		}
		if fps < 5 {
			fps = 5
		}
	default:
		if fps <= 0 {
			if quality == "tiny" {
				fps = 30
			} else if meta.Capture.FPS > 0 {
				fps = meta.Capture.FPS
			} else {
				fps = 60
			}
		}
		if fps > 60 {
			fps = 60
		}
		if fps < 10 {
			fps = 10
		}
	}

	cutsForPlan := cuts
	if req.EndCard != nil {
		normEndCard, normErr := NormalizeOutroSpec(req.EndCard)
		if normErr != nil {
			return ExportProfile{}, CompiledEDL{}, normErr
		}
		cutsForPlan.Canvas.Outro = normEndCard
	}
	plan, err := CompileEDLWithMarkers(cutsForPlan, meta, markers, req.AspectRatio, fps)
	if err != nil {
		return ExportProfile{}, CompiledEDL{}, err
	}
	aspect := cutsForPlan.Canvas.AspectRatio
	if req.AspectRatio != "" {
		aspect = req.AspectRatio
	}
	if aspect == "" {
		aspect = Aspect16x9
	}
	outW, outH, err := OutputDimensionsForSource(aspect, resolution, meta.Capture.Width, meta.Capture.Height)
	if err != nil {
		return ExportProfile{}, CompiledEDL{}, err
	}
	plan.OutWidth = outW
	plan.OutHeight = outH
	plan.FPS = fps

	// CRF resolution.
	crf := 23
	switch quality {
	case "tiny":
		crf = 30
	case "balanced", "standard":
		crf = 23
	case "high":
		crf = 18
	case "custom":
		crf = req.CRF
		if crf == 0 {
			crf = 23
		}
		if crf < 14 {
			crf = 14
		}
		if crf > 36 {
			crf = 36
		}
	case "target_size":
		crf = 23
	}

	includeAudio := req.IncludeAudio == nil || *req.IncludeAudio
	hasAudio := includeAudio && (meta.Capture.DesktopAudio || meta.Capture.Microphone) &&
		format != ExportFormatGIF && format != ExportFormatWebP

	audioKbps := 0
	if hasAudio {
		switch format {
		case ExportFormatWebM:
			audioKbps = 96
		default:
			audioKbps = 128
		}
	}

	durSec := float64(plan.TotalOutMs) / 1000.0
	if durSec <= 0 {
		durSec = float64(meta.DurationMediaMs) / 1000.0
	}
	if durSec < 0.1 {
		durSec = 0.1
	}

	targetMB := req.TargetSizeMB
	if quality == "target_size" && targetMB <= 0 {
		targetMB = 25.0
	}
	if targetMB > 0 && targetMB < 0.5 {
		targetMB = 0.5
	}

	var videoKbps int
	var estBytes, minBytes, maxBytes int64

	if quality == "target_size" && format != ExportFormatGIF && format != ExportFormatWebP {
		// Reserve 6% for container overhead so 2-pass lands cleanly under the user's MB cap.
		usableBits := targetMB * 0.94 * 8.0 * 1024.0 * 1024.0
		totalKbps := int(math.Floor(usableBits / (durSec * 1000.0)))
		if hasAudio && totalKbps < 320 {
			audioKbps = 64
		}
		videoKbps = totalKbps - audioKbps
		if videoKbps < 120 {
			videoKbps = 120
		}
		estBytes = int64(math.Round((float64(videoKbps+audioKbps) * 1000.0 / 8.0) * durSec))
		capBytes := int64(math.Round(targetMB * 1024.0 * 1024.0))
		if estBytes > capBytes {
			estBytes = capBytes
		}
		minBytes = int64(math.Round(float64(estBytes) * 0.90))
		maxBytes = capBytes
	} else if encoder == "videotoolbox" {
		mult := videoToolboxMultiplier(quality)
		bps := float64(outW*outH) * mult
		if codec == ExportCodecHEVC {
			bps *= 0.72
		}
		videoKbps = int(math.Round(bps / 1000.0))
		if videoKbps < 120 {
			videoKbps = 120
		}
		estBytes = int64(math.Round((float64(videoKbps+audioKbps) * 1000.0 / 8.0) * durSec))
		minBytes = int64(math.Round(float64(estBytes) * 0.80))
		maxBytes = int64(math.Round(float64(estBytes) * 1.20))
	} else {
		// Screen-recording-calibrated CRF estimation model:
		// 1080p@30fps screen capture at H.264 CRF 23 averages ~900 kbps.
		pixelFactor := math.Pow(float64(outW*outH)/(1920.0*1080.0), 0.80)
		fpsFactor := math.Pow(float64(fps)/30.0, 0.45)
		crfFactor := math.Pow(2.0, float64(23-crf)/6.0)
		codecFactor := 1.0
		switch codec {
		case ExportCodecHEVC:
			codecFactor = 0.72
		case ExportCodecVP9:
			codecFactor = 0.75
		case ExportCodecGIF:
			codecFactor = 2.80
		case ExportCodecWebP:
			codecFactor = 1.15
		}
		videoKbps = int(math.Round(900.0 * pixelFactor * fpsFactor * crfFactor * codecFactor))
		if videoKbps < 80 {
			videoKbps = 80
		}
		estBytes = int64(math.Round((float64(videoKbps+audioKbps) * 1000.0 / 8.0) * durSec))
		minBytes = int64(math.Round(float64(estBytes) * 0.65))
		maxBytes = int64(math.Round(float64(estBytes) * 1.45))
	}

	return ExportProfile{
		Format:          format,
		Codec:           codec,
		Quality:         quality,
		CRF:             crf,
		TargetSizeMB:    targetMB,
		Resolution:      resolution,
		Encoder:         encoder,
		OutWidth:        outW,
		OutHeight:       outH,
		FPS:             fps,
		VideoKbps:       videoKbps,
		AudioKbps:       audioKbps,
		HasAudio:        hasAudio,
		EstimatedBytes:  estBytes,
		EstimatedMin:    minBytes,
		EstimatedMax:    maxBytes,
		WebPEncoderName: webpEnc,
	}, plan, nil
}

func videoToolboxMultiplier(quality string) float64 {
	switch quality {
	case "tiny":
		return 0.9
	case "standard":
		return 2.2
	case "high":
		return 4.5
	case "intermediate":
		return 6.0
	default: // "balanced"
		return 1.6
	}
}

// EncodeWithFFmpeg transcodes a composited intermediate video file into the
// requested format/codec/quality/target-size with real progress reporting.
func EncodeWithFFmpeg(
	ctx context.Context,
	inputPath string,
	outputPath string,
	profile ExportProfile,
	durationMs int64,
	hasAudio bool,
	onProgress func(float64),
) error {
	ff := ProbeFFmpeg()
	if !ff.Available {
		return ErrFFmpegUnavailable
	}
	if durationMs <= 0 {
		durationMs = 1000
	}

	if err := os.MkdirAll(filepath.Dir(outputPath), 0o755); err != nil {
		return fmt.Errorf("create output directory: %w", err)
	}

	switch profile.Format {
	case ExportFormatGIF:
		return encodeGIFWithFFmpeg(ctx, ff.Path, inputPath, outputPath, profile, durationMs, onProgress)
	case ExportFormatWebP:
		return encodeWebPWithFFmpeg(ctx, ff.Path, inputPath, outputPath, profile, durationMs, onProgress)
	}

	if profile.Quality == "target_size" {
		return encodeTargetSizeTwoPass(ctx, ff.Path, inputPath, outputPath, profile, durationMs, hasAudio, onProgress)
	}

	args := []string{"-y", "-hide_banner", "-loglevel", "error", "-i", inputPath}
	vp9Threads := clampInt(runtime.NumCPU(), 2, 8)
	switch profile.Codec {
	case ExportCodecHEVC:
		hevcCRF := clampInt(profile.CRF+2, 16, 40)
		args = append(args,
			"-c:v", "libx265",
			"-crf", strconv.Itoa(hevcCRF),
			"-preset", "veryfast",
			"-x265-params", "log-level=error",
			"-tag:v", "hvc1",
			"-pix_fmt", "yuv420p",
			"-movflags", "+faststart",
		)
		args = appendAudioArgs(args, hasAudio, "aac", profile.AudioKbps)
	case ExportCodecVP9:
		vp9CRF := clampInt(profile.CRF+6, 18, 48)
		args = append(args,
			"-c:v", "libvpx-vp9",
			"-crf", strconv.Itoa(vp9CRF),
			"-b:v", "0",
			"-row-mt", "1",
			"-tile-columns", "2",
			"-threads", strconv.Itoa(vp9Threads),
			"-deadline", "realtime",
			"-cpu-used", "6",
			"-pix_fmt", "yuv420p",
		)
		args = appendAudioArgs(args, hasAudio, "libopus", profile.AudioKbps)
	default: // h264
		args = append(args,
			"-c:v", "libx264",
			"-crf", strconv.Itoa(profile.CRF),
			"-preset", "veryfast",
			"-pix_fmt", "yuv420p",
			"-movflags", "+faststart",
		)
		args = appendAudioArgs(args, hasAudio, "aac", profile.AudioKbps)
	}
	args = append(args, "-progress", "pipe:1", "-nostats", outputPath)

	if err := runFFmpegWithProgress(ctx, ff.Path, args, durationMs, onProgress); err != nil {
		_ = os.Remove(outputPath)
		return err
	}
	return nil
}

func encodeGIFWithFFmpeg(
	ctx context.Context,
	ffmpegBin string,
	inputPath string,
	outputPath string,
	profile ExportProfile,
	durationMs int64,
	onProgress func(float64),
) error {
	scaleW := profile.OutWidth
	if scaleW <= 0 {
		scaleW = 960
	}
	fps := profile.FPS
	if fps <= 0 {
		fps = 15
	}

	// For short clips (<= 20s), decode and scale once via split+palettegen+paletteuse
	// in a single ffmpeg process (~1.8x faster with identical palette quality).
	if durationMs <= 20_000 {
		filter := fmt.Sprintf(
			"fps=%d,scale=%d:-2:flags=lanczos,split[s0][s1];[s0]palettegen=stats_mode=diff[p];[s1][p]paletteuse=dither=bayer:bayer_scale=3",
			fps, scaleW,
		)
		args := []string{
			"-y", "-hide_banner", "-loglevel", "error",
			"-i", inputPath,
			"-filter_complex", filter,
			"-an",
			"-progress", "pipe:1", "-nostats",
			outputPath,
		}
		if err := runFFmpegWithProgress(ctx, ffmpegBin, args, durationMs, onProgress); err != nil {
			_ = os.Remove(outputPath)
			return err
		}
		return nil
	}

	tmpDir, err := os.MkdirTemp("", "edzet-gif-*")
	if err != nil {
		return fmt.Errorf("create gif temp dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	palettePath := filepath.Join(tmpDir, "palette.png")

	// Pass 1: palette generation (0.0 -> 0.35 of ffmpeg stage).
	p1Filter := fmt.Sprintf("fps=%d,scale=%d:-2:flags=lanczos,palettegen=stats_mode=diff", fps, scaleW)
	p1Args := []string{
		"-y", "-hide_banner", "-loglevel", "error",
		"-i", inputPath,
		"-vf", p1Filter,
		"-an",
		"-progress", "pipe:1", "-nostats",
		palettePath,
	}
	if err := runFFmpegWithProgress(ctx, ffmpegBin, p1Args, durationMs, func(p float64) {
		if onProgress != nil {
			onProgress(p * 0.35)
		}
	}); err != nil {
		return err
	}

	// Pass 2: paletteuse encode (0.35 -> 1.0 of ffmpeg stage).
	p2Filter := fmt.Sprintf("fps=%d,scale=%d:-2:flags=lanczos [x]; [x][1:v] paletteuse=dither=bayer:bayer_scale=3", fps, scaleW)
	p2Args := []string{
		"-y", "-hide_banner", "-loglevel", "error",
		"-i", inputPath,
		"-i", palettePath,
		"-lavfi", p2Filter,
		"-an",
		"-progress", "pipe:1", "-nostats",
		outputPath,
	}
	if err := runFFmpegWithProgress(ctx, ffmpegBin, p2Args, durationMs, func(p float64) {
		if onProgress != nil {
			onProgress(0.35 + p*0.65)
		}
	}); err != nil {
		_ = os.Remove(outputPath)
		return err
	}
	return nil
}

func encodeWebPWithFFmpeg(
	ctx context.Context,
	ffmpegBin string,
	inputPath string,
	outputPath string,
	profile ExportProfile,
	durationMs int64,
	onProgress func(float64),
) error {
	enc := profile.WebPEncoderName
	if enc == "" {
		enc = "libwebp"
	}
	q := clampInt(100-(profile.CRF-14)*3, 40, 90)
	fps := profile.FPS
	if fps <= 0 {
		fps = 20
	}
	scaleW := profile.OutWidth
	if scaleW <= 0 {
		scaleW = 1080
	}
	vf := fmt.Sprintf("fps=%d,scale=%d:-2:flags=lanczos", fps, scaleW)
	args := []string{
		"-y", "-hide_banner", "-loglevel", "error",
		"-i", inputPath,
		"-vf", vf,
		"-c:v", enc,
		"-lossless", "0",
		"-compression_level", "4",
		"-q:v", strconv.Itoa(q),
		"-loop", "0",
		"-an",
		"-progress", "pipe:1", "-nostats",
		outputPath,
	}
	if err := runFFmpegWithProgress(ctx, ffmpegBin, args, durationMs, onProgress); err != nil {
		_ = os.Remove(outputPath)
		return err
	}
	return nil
}

func encodeTargetSizeTwoPass(
	ctx context.Context,
	ffmpegBin string,
	inputPath string,
	outputPath string,
	profile ExportProfile,
	durationMs int64,
	hasAudio bool,
	onProgress func(float64),
) error {
	passDir, err := os.MkdirTemp("", "edzet-2pass-*")
	if err != nil {
		return fmt.Errorf("create 2-pass temp dir: %w", err)
	}
	defer os.RemoveAll(passDir)

	passLog := filepath.Join(passDir, "ffmpeg2pass")
	vBitrate := fmt.Sprintf("%dk", profile.VideoKbps)
	maxRate := fmt.Sprintf("%dk", int(math.Round(float64(profile.VideoKbps)*1.4)))
	bufSize := fmt.Sprintf("%dk", profile.VideoKbps*2)

	var p1Args, p2Args []string
	vp9Threads := clampInt(runtime.NumCPU(), 2, 8)
	switch profile.Codec {
	case ExportCodecHEVC:
		statsFile := passLog + ".log"
		p1Args = []string{
			"-y", "-hide_banner", "-loglevel", "error",
			"-i", inputPath,
			"-c:v", "libx265",
			"-b:v", vBitrate,
			"-preset", "veryfast",
			"-pix_fmt", "yuv420p",
			"-x265-params", "pass=1:log-level=error:stats=" + statsFile,
			"-an",
			"-f", "null",
			"-progress", "pipe:1", "-nostats",
			os.DevNull,
		}
		p2Args = []string{
			"-y", "-hide_banner", "-loglevel", "error",
			"-i", inputPath,
			"-c:v", "libx265",
			"-b:v", vBitrate,
			"-preset", "veryfast",
			"-tag:v", "hvc1",
			"-pix_fmt", "yuv420p",
			"-x265-params", "pass=2:log-level=error:stats=" + statsFile,
			"-movflags", "+faststart",
		}
		p2Args = appendAudioArgs(p2Args, hasAudio, "aac", profile.AudioKbps)
		p2Args = append(p2Args, "-progress", "pipe:1", "-nostats", outputPath)

	case ExportCodecVP9:
		p1Args = []string{
			"-y", "-hide_banner", "-loglevel", "error",
			"-i", inputPath,
			"-c:v", "libvpx-vp9",
			"-b:v", vBitrate,
			"-pass", "1",
			"-passlogfile", passLog,
			"-row-mt", "1",
			"-tile-columns", "2",
			"-threads", strconv.Itoa(vp9Threads),
			"-deadline", "good",
			"-cpu-used", "4",
			"-pix_fmt", "yuv420p",
			"-an",
			"-f", "null",
			"-progress", "pipe:1", "-nostats",
			os.DevNull,
		}
		p2Args = []string{
			"-y", "-hide_banner", "-loglevel", "error",
			"-i", inputPath,
			"-c:v", "libvpx-vp9",
			"-b:v", vBitrate,
			"-pass", "2",
			"-passlogfile", passLog,
			"-row-mt", "1",
			"-tile-columns", "2",
			"-threads", strconv.Itoa(vp9Threads),
			"-deadline", "good",
			"-cpu-used", "4",
			"-pix_fmt", "yuv420p",
		}
		p2Args = appendAudioArgs(p2Args, hasAudio, "libopus", profile.AudioKbps)
		p2Args = append(p2Args, "-progress", "pipe:1", "-nostats", outputPath)

	default: // h264
		p1Args = []string{
			"-y", "-hide_banner", "-loglevel", "error",
			"-i", inputPath,
			"-c:v", "libx264",
			"-b:v", vBitrate,
			"-maxrate", maxRate,
			"-bufsize", bufSize,
			"-preset", "veryfast",
			"-pix_fmt", "yuv420p",
			"-pass", "1",
			"-passlogfile", passLog,
			"-an",
			"-f", "null",
			"-progress", "pipe:1", "-nostats",
			os.DevNull,
		}
		p2Args = []string{
			"-y", "-hide_banner", "-loglevel", "error",
			"-i", inputPath,
			"-c:v", "libx264",
			"-b:v", vBitrate,
			"-maxrate", maxRate,
			"-bufsize", bufSize,
			"-preset", "faster",
			"-pix_fmt", "yuv420p",
			"-pass", "2",
			"-passlogfile", passLog,
			"-movflags", "+faststart",
		}
		p2Args = appendAudioArgs(p2Args, hasAudio, "aac", profile.AudioKbps)
		p2Args = append(p2Args, "-progress", "pipe:1", "-nostats", outputPath)
	}

	if err := runFFmpegWithProgress(ctx, ffmpegBin, p1Args, durationMs, func(p float64) {
		if onProgress != nil {
			onProgress(p * 0.45)
		}
	}); err != nil {
		return err
	}
	if err := runFFmpegWithProgress(ctx, ffmpegBin, p2Args, durationMs, func(p float64) {
		if onProgress != nil {
			onProgress(0.45 + p*0.55)
		}
	}); err != nil {
		_ = os.Remove(outputPath)
		return err
	}
	return nil
}

func appendAudioArgs(args []string, hasAudio bool, codec string, kbps int) []string {
	if !hasAudio || kbps <= 0 {
		return append(args, "-an")
	}
	return append(args, "-c:a", codec, "-b:a", fmt.Sprintf("%dk", kbps))
}

func runFFmpegWithProgress(ctx context.Context, ffmpegBin string, args []string, durationMs int64, onProgress func(float64)) error {
	cmd := exec.CommandContext(ctx, ffmpegBin, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("ffmpeg stdout pipe: %w", err)
	}
	var stderrBuf bytes.Buffer
	cmd.Stderr = &stderrBuf

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start ffmpeg: %w", err)
	}

	durUs := float64(durationMs) * 1000.0
	if durUs <= 0 {
		durUs = 1_000_000.0
	}

	sc := bufio.NewScanner(stdout)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		switch {
		case strings.HasPrefix(line, "out_time_us="):
			if us, pErr := strconv.ParseInt(strings.TrimPrefix(line, "out_time_us="), 10, 64); pErr == nil && us >= 0 && onProgress != nil {
				onProgress(clampFloat(float64(us)/durUs, 0, 1))
			}
		case strings.HasPrefix(line, "out_time_ms="):
			// Note: ffmpeg reports out_time_ms in microseconds.
			if us, pErr := strconv.ParseInt(strings.TrimPrefix(line, "out_time_ms="), 10, 64); pErr == nil && us >= 0 && onProgress != nil {
				onProgress(clampFloat(float64(us)/durUs, 0, 1))
			}
		case line == "progress=end":
			if onProgress != nil {
				onProgress(1.0)
			}
		}
	}
	_, _ = io.Copy(io.Discard, stdout)

	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		errMsg := strings.TrimSpace(stderrBuf.String())
		if errMsg != "" {
			return fmt.Errorf("ffmpeg encode failed: %s", errMsg)
		}
		return fmt.Errorf("ffmpeg encode failed: %w", err)
	}
	return nil
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// ProbeVideoDurationMs probes the duration of a media file in milliseconds using ffmpeg.
func ProbeVideoDurationMs(ctx context.Context, videoPath string) (int64, error) {
	ff := ProbeFFmpeg()
	if !ff.Available {
		return 0, ErrFFmpegUnavailable
	}
	runCtx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		runCtx, cancel = context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
	}
	cmd := exec.CommandContext(runCtx, ff.Path, "-hide_banner", "-i", videoPath)
	out, _ := cmd.CombinedOutput()
	if m := reFFmpegDuration.FindSubmatch(out); len(m) == 4 {
		hours, err1 := strconv.ParseFloat(string(m[1]), 64)
		mins, err2 := strconv.ParseFloat(string(m[2]), 64)
		secs, err3 := strconv.ParseFloat(string(m[3]), 64)
		if err1 == nil && err2 == nil && err3 == nil {
			totalSec := hours*3600.0 + mins*60.0 + secs
			if totalSec >= 0 {
				return int64(math.Round(totalSec * 1000.0)), nil
			}
		}
	}
	if runCtx.Err() != nil {
		return 0, runCtx.Err()
	}
	return 0, fmt.Errorf("could not determine video duration for %s", filepath.Base(videoPath))
}

const (
	extractFrameEndOffsetMs         int64 = 80
	extractFrameEndFallbackOffsetMs int64 = 250
)

// ExtractFramePNG extracts a single crisp lossless PNG frame from videoPath into
// outputPath at atMs (or at last-0.08s with a -0.25s fallback when fromEnd is
// true) using ffmpeg.
func ExtractFramePNG(ctx context.Context, videoPath, outputPath string, atMs int64, fromEnd bool) (FrameExtractResult, error) {
	ff := ProbeFFmpeg()
	if !ff.Available {
		return FrameExtractResult{}, ErrFFmpegUnavailable
	}
	if err := os.MkdirAll(filepath.Dir(outputPath), 0o755); err != nil {
		return FrameExtractResult{}, fmt.Errorf("create output directory: %w", err)
	}

	durMs, _ := ProbeVideoDurationMs(ctx, videoPath)
	targetMs := atMs
	if fromEnd {
		if durMs > 0 {
			targetMs = clampInt64(durMs-extractFrameEndOffsetMs, 0, durMs)
		} else {
			targetMs = 0
		}
	}
	if targetMs < 0 {
		targetMs = 0
	}
	if !fromEnd && durMs > 0 && targetMs >= durMs {
		if durMs > 40 {
			targetMs = durMs - 40
		} else {
			targetMs = 0
		}
	}

	runCtx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		runCtx, cancel = context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
	}

	runExtract := func(args []string) error {
		cmd := exec.CommandContext(runCtx, ff.Path, args...)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			if runCtx.Err() != nil {
				return runCtx.Err()
			}
			msg := strings.TrimSpace(stderr.String())
			if msg != "" {
				return fmt.Errorf("ffmpeg extract frame failed: %s", msg)
			}
			return fmt.Errorf("ffmpeg extract frame failed: %w", err)
		}
		st, err := os.Stat(outputPath)
		if err != nil || st.Size() == 0 {
			return errors.New("ffmpeg produced no frame at requested timestamp")
		}
		return nil
	}

	buildSeekArgs := func(flag, val string) []string {
		return []string{
			"-y", "-hide_banner", "-loglevel", "error",
			flag, val,
			"-i", videoPath,
			"-frames:v", "1",
			"-c:v", "png",
			"-compression_level", "3",
			outputPath,
		}
	}

	var primaryArgs []string
	if fromEnd && durMs <= 0 {
		primaryArgs = buildSeekArgs("-sseof", fmt.Sprintf("-%.3f", float64(extractFrameEndOffsetMs)/1000.0))
	} else {
		primaryArgs = buildSeekArgs("-ss", fmt.Sprintf("%.3f", float64(targetMs)/1000.0))
	}

	err := runExtract(primaryArgs)
	if err != nil && runCtx.Err() == nil {
		// Retry at -250ms when trailing frame seek produces no output (or short/EOF alignment).
		var fbErr error
		if fromEnd && durMs > 0 {
			fbMs := clampInt64(durMs-extractFrameEndFallbackOffsetMs, 0, durMs)
			fbErr = runExtract(buildSeekArgs("-ss", fmt.Sprintf("%.3f", float64(fbMs)/1000.0)))
			if fbErr == nil {
				targetMs = fbMs
			}
		} else {
			fbErr = runExtract(buildSeekArgs("-sseof", fmt.Sprintf("-%.3f", float64(extractFrameEndFallbackOffsetMs)/1000.0)))
		}
		if fbErr != nil && fromEnd && durMs > 0 {
			fbErr = runExtract(buildSeekArgs("-sseof", fmt.Sprintf("-%.3f", float64(extractFrameEndFallbackOffsetMs)/1000.0)))
			if fbErr == nil {
				targetMs = clampInt64(durMs-extractFrameEndFallbackOffsetMs, 0, durMs)
			}
		}
		if fbErr != nil {
			firstFrameArgs := []string{
				"-y", "-hide_banner", "-loglevel", "error",
				"-i", videoPath,
				"-frames:v", "1",
				"-c:v", "png",
				"-compression_level", "3",
				outputPath,
			}
			if ffErr := runExtract(firstFrameArgs); ffErr != nil {
				_ = os.Remove(outputPath)
				return FrameExtractResult{}, err
			}
			targetMs = 0
		}
	} else if err != nil {
		_ = os.Remove(outputPath)
		return FrameExtractResult{}, err
	}

	f, err := os.Open(outputPath)
	if err != nil {
		return FrameExtractResult{}, err
	}
	cfg, cfgErr := png.DecodeConfig(f)
	info, statErr := f.Stat()
	_ = f.Close()
	if cfgErr != nil {
		_ = os.Remove(outputPath)
		return FrameExtractResult{}, fmt.Errorf("invalid png output: %w", cfgErr)
	}
	var sz int64
	if statErr == nil {
		sz = info.Size()
	}
	return FrameExtractResult{
		OutputPath: outputPath,
		Width:      cfg.Width,
		Height:     cfg.Height,
		Bytes:      sz,
		AtMs:       targetMs,
	}, nil
}
