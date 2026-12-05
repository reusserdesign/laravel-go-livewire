package livewire

import (
	"errors"
	"strings"
	"time"

	"go.laravel.com/config"
)

// Config is the package's settings, after config/livewire.php. Each field
// reads an environment variable; configure functions passed to [New] may
// change any of them in code.
type Config struct {
	// Components are the registered components. Add them with [Components].
	Components []Definition
	// Synthesizers carry property types the default conversion doesn't fit.
	// They are tried in order before the built-in ones.
	Synthesizers []Synthesizer

	// Prefix is the path the endpoints live under: the update endpoint at
	// {Prefix}/update, the script at {Prefix}/livewire.js, and uploads at
	// {Prefix}/upload-file. LIVEWIRE_PREFIX sets it; it defaults to
	// /livewire.
	Prefix string
	// AssetURL replaces the URL of livewire.js in the script tag, such as a
	// CDN copy. LIVEWIRE_ASSET_URL sets it.
	AssetURL string
	// InjectAssets adds Livewire's styles and script to every HTML page that
	// renders a component and doesn't include them already.
	// LIVEWIRE_INJECT_ASSETS sets it; it is on unless set.
	InjectAssets bool
	// CSPSafe serves the CSP-safe build of livewire.js, which evaluates
	// expressions without eval. LIVEWIRE_CSP_SAFE sets it.
	CSPSafe bool

	// ViewPrefix is where component views live: a component named
	// "posts.create" renders the view "{ViewPrefix}.posts.create".
	// LIVEWIRE_VIEW_PATH sets it; it defaults to "livewire", that is
	// resources/views/livewire.
	ViewPrefix string
	// Layout is the view that full-page components render inside, as
	// component_layout. LIVEWIRE_LAYOUT sets it; it defaults to
	// "layouts.app". The layout receives a [Page] value.
	Layout string
	// Placeholder is the view lazy components render until they load, as
	// component_placeholder. LIVEWIRE_COMPONENT_PLACEHOLDER sets it.
	Placeholder string
	// ComponentsDir is where make:livewire writes components, relative to the
	// application's base path. LIVEWIRE_CLASS_PATH sets it; it defaults to
	// "components".
	ComponentsDir string

	// RenderOnRedirect renders a component that redirects, as
	// render_on_redirect. LIVEWIRE_RENDER_ON_REDIRECT sets it.
	RenderOnRedirect bool
	// ShowProgressBar shows wire:navigate's progress bar.
	// LIVEWIRE_NAVIGATE_SHOW_PROGRESS_BAR sets it; it is on unless set.
	ShowProgressBar bool
	// ProgressBarColor colors wire:navigate's progress bar.
	// LIVEWIRE_NAVIGATE_PROGRESS_BAR_COLOR sets it; it defaults to #2299dd.
	ProgressBarColor string
	// ReleaseToken is stored in every snapshot; changing it on deploy makes
	// pages rendered by an older release reload instead of sending stale
	// snapshots. LIVEWIRE_RELEASE_TOKEN sets it; it defaults to "a".
	ReleaseToken string

	// Payload limits what a single update request may carry.
	Payload PayloadLimits
	// Uploads configures temporary file uploads.
	Uploads UploadConfig
}

// PayloadLimits bound update requests, as livewire.payload.
type PayloadLimits struct {
	// MaxSize is the largest request body in bytes. LIVEWIRE_PAYLOAD_MAX_SIZE
	// sets it; it defaults to 1 MiB. Zero turns the check off.
	MaxSize int
	// MaxNestingDepth is the deepest dotted property path an update may set.
	// LIVEWIRE_PAYLOAD_MAX_NESTING_DEPTH sets it; it defaults to 10.
	MaxNestingDepth int
	// MaxCalls is the most actions one component update may call.
	// LIVEWIRE_PAYLOAD_MAX_CALLS sets it; it defaults to 50.
	MaxCalls int
	// MaxComponents is the most components one request may update.
	// LIVEWIRE_PAYLOAD_MAX_COMPONENTS sets it; it defaults to 200.
	MaxComponents int
}

// UploadConfig configures temporary file uploads, as
// livewire.temporary_file_upload.
type UploadConfig struct {
	// Disk is the storage disk that holds uploads until a component stores
	// them. LIVEWIRE_TEMPORARY_FILE_UPLOAD_DISK sets it; empty uses the
	// default disk.
	Disk string
	// Directory is the directory on Disk that holds them.
	// LIVEWIRE_TEMPORARY_FILE_UPLOAD_DIRECTORY sets it; it defaults to
	// livewire-tmp.
	Directory string
	// MaxSize is the largest upload in kilobytes, as the default max:12288
	// rule. LIVEWIRE_TEMPORARY_FILE_UPLOAD_MAX_SIZE sets it.
	MaxSize int
	// MaxUploadTime is how long a signed upload URL stays valid.
	// LIVEWIRE_TEMPORARY_FILE_UPLOAD_MAX_UPLOAD_TIME sets it in minutes; it
	// defaults to 5.
	MaxUploadTime time.Duration
	// Cleanup deletes temporary uploads older than a day whenever an upload
	// finishes. LIVEWIRE_TEMPORARY_FILE_UPLOAD_CLEANUP sets it; it is on
	// unless set.
	Cleanup bool
	// PreviewMimes are the extensions whose uploads may be previewed through
	// a temporary URL.
	PreviewMimes []string
}

func configFromEnv(env *config.Env) Config {
	return Config{
		Prefix:           env.String("LIVEWIRE_PREFIX", "/livewire"),
		AssetURL:         env.String("LIVEWIRE_ASSET_URL", ""),
		InjectAssets:     env.Bool("LIVEWIRE_INJECT_ASSETS", true),
		CSPSafe:          env.Bool("LIVEWIRE_CSP_SAFE", false),
		ViewPrefix:       env.String("LIVEWIRE_VIEW_PATH", "livewire"),
		Layout:           env.String("LIVEWIRE_LAYOUT", "layouts.app"),
		Placeholder:      env.String("LIVEWIRE_COMPONENT_PLACEHOLDER", ""),
		ComponentsDir:    env.String("LIVEWIRE_CLASS_PATH", "components"),
		RenderOnRedirect: env.Bool("LIVEWIRE_RENDER_ON_REDIRECT", false),
		ShowProgressBar:  env.Bool("LIVEWIRE_NAVIGATE_SHOW_PROGRESS_BAR", true),
		ProgressBarColor: env.String("LIVEWIRE_NAVIGATE_PROGRESS_BAR_COLOR", "#2299dd"),
		ReleaseToken:     env.String("LIVEWIRE_RELEASE_TOKEN", "a"),
		Payload: PayloadLimits{
			MaxSize:         env.Int("LIVEWIRE_PAYLOAD_MAX_SIZE", 1024*1024),
			MaxNestingDepth: env.Int("LIVEWIRE_PAYLOAD_MAX_NESTING_DEPTH", 10),
			MaxCalls:        env.Int("LIVEWIRE_PAYLOAD_MAX_CALLS", 50),
			MaxComponents:   env.Int("LIVEWIRE_PAYLOAD_MAX_COMPONENTS", 200),
		},
		Uploads: UploadConfig{
			Disk:          env.String("LIVEWIRE_TEMPORARY_FILE_UPLOAD_DISK", ""),
			Directory:     env.String("LIVEWIRE_TEMPORARY_FILE_UPLOAD_DIRECTORY", "livewire-tmp"),
			MaxSize:       env.Int("LIVEWIRE_TEMPORARY_FILE_UPLOAD_MAX_SIZE", 12288),
			MaxUploadTime: time.Duration(env.Int("LIVEWIRE_TEMPORARY_FILE_UPLOAD_MAX_UPLOAD_TIME", 5)) * time.Minute,
			Cleanup:       env.Bool("LIVEWIRE_TEMPORARY_FILE_UPLOAD_CLEANUP", true),
			PreviewMimes: []string{
				"png", "gif", "bmp", "svg", "wav", "mp4",
				"mov", "avi", "wmv", "mp3", "m4a",
				"jpg", "jpeg", "mpga", "webp", "wma",
			},
		},
	}
}

func (cfg *Config) validate() error {
	cfg.Prefix = "/" + strings.Trim(cfg.Prefix, "/")
	if cfg.Prefix == "/" {
		return errors.New("livewire: LIVEWIRE_PREFIX can't be the root path")
	}
	cfg.ViewPrefix = strings.Trim(cfg.ViewPrefix, ".")
	cfg.Uploads.Directory = strings.Trim(cfg.Uploads.Directory, "/")
	if cfg.Uploads.Directory == "" {
		cfg.Uploads.Directory = "livewire-tmp"
	}
	if cfg.Uploads.MaxUploadTime <= 0 {
		return errors.New("livewire: LIVEWIRE_TEMPORARY_FILE_UPLOAD_MAX_UPLOAD_TIME must be at least one minute")
	}

	return nil
}
