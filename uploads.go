package livewire

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path"
	"reflect"
	"slices"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/storage"
	"go.laravel.com/urls"
	"go.laravel.com/web"
)

// TemporaryUpload is a file the browser uploaded for a component property,
// as TemporaryUploadedFile: wire:model on a file input uploads the file to a
// temporary directory, and sets the property to the upload. Store it to keep
// it:
//
//	type UploadPhoto struct {
//		livewire.Component
//		Photo *livewire.TemporaryUpload `json:"photo"`
//	}
//
//	func (c *UploadPhoto) Save(ctx context.Context) error {
//		_, err := c.Photo.Store(ctx, storage.From(ctx), "photos")
//		return err
//	}
//
// TemporaryUpload implements validation.File, so rule.File, rule.Mimes,
// and rule.Max check it like any upload.
type TemporaryUpload struct {
	// Filename is the upload's name in the temporary directory.
	Filename string

	lw   *Livewire
	ctx  context.Context
	meta *uploadMeta
}

type uploadMeta struct {
	Name string `json:"name"`
	Type string `json:"type"`
	Size int64  `json:"size"`
}

// Path returns the upload's path on the temporary upload disk.
func (u *TemporaryUpload) Path() string {
	return u.lw.config.Uploads.Directory + "/" + u.Filename
}

func (u *TemporaryUpload) context() context.Context {
	if u.ctx == nil {
		return context.Background()
	}

	return u.ctx
}

func (u *TemporaryUpload) disk(ctx context.Context) *storage.Disk {
	return u.lw.uploadDisk(ctx)
}

func (u *TemporaryUpload) loadMeta() uploadMeta {
	if u.meta != nil {
		return *u.meta
	}
	m := uploadMeta{Name: u.Filename}
	if u.lw != nil {
		if raw, err := u.disk(u.context()).Get(u.context(), u.Path()+".json"); err == nil {
			_ = json.Unmarshal(raw, &m)
		}
	}
	u.meta = &m

	return m
}

// Name returns the file's name on the user's computer.
func (u *TemporaryUpload) Name() string { return u.loadMeta().Name }

// Size returns the file's size in bytes.
func (u *TemporaryUpload) Size() int64 { return u.loadMeta().Size }

// ContentType returns the file's MIME type.
func (u *TemporaryUpload) ContentType() string {
	if t := u.loadMeta().Type; t != "" {
		return t
	}

	return "application/octet-stream"
}

// Extension returns the extension of the file's original name, without the
// dot.
func (u *TemporaryUpload) Extension() string {
	if ext := strings.TrimPrefix(path.Ext(u.Name()), "."); ext != "" {
		return strings.ToLower(ext)
	}
	if exts, _ := mime.ExtensionsByType(u.ContentType()); len(exts) > 0 {
		return strings.TrimPrefix(exts[0], ".")
	}

	return "bin"
}

// Open opens the uploaded file for reading.
func (u *TemporaryUpload) Open() (io.ReadCloser, error) {
	return u.disk(u.context()).Open(u.Path())
}

// Get returns the file's contents.
func (u *TemporaryUpload) Get(ctx context.Context) ([]byte, error) {
	return u.disk(ctx).Get(ctx, u.Path())
}

// Store moves the upload to directory on disk under a random name with the
// file's extension, and returns its path there.
func (u *TemporaryUpload) Store(ctx context.Context, disk *storage.Disk, directory string) (string, error) {
	return u.StoreAs(ctx, disk, directory, randomString(40)+"."+u.Extension())
}

// StoreAs moves the upload to directory on disk as name, and returns its path
// there.
func (u *TemporaryUpload) StoreAs(ctx context.Context, disk *storage.Disk, directory, name string) (string, error) {
	dest := strings.Trim(directory, "/")
	if dest != "" {
		dest += "/"
	}
	dest += name
	if err := u.disk(ctx).CopyToDisk(ctx, u.Path(), disk, dest); err != nil {
		return "", err
	}

	return dest, nil
}

// Delete removes the temporary file.
func (u *TemporaryUpload) Delete(ctx context.Context) error {
	disk := u.disk(ctx)

	return errors.Join(disk.Delete(ctx, u.Path()), disk.Delete(ctx, u.Path()+".json"))
}

// IsPreviewable reports whether the upload's type may be shown through
// [TemporaryUpload.TemporaryURL].
func (u *TemporaryUpload) IsPreviewable() bool {
	return slices.Contains(u.lw.config.Uploads.PreviewMimes, u.Extension())
}

// TemporaryURL returns a signed URL that shows the upload, such as an image
// preview, for as long as uploads stay valid.
func (u *TemporaryUpload) TemporaryURL(ctx context.Context) (string, error) {
	if !u.IsPreviewable() {
		return "", fmt.Errorf("livewire: file with extension [%s] is not previewable", u.Extension())
	}

	return urls.TemporarySignedRoute(ctx, "livewire.preview-file", 30*time.Minute, "filename", u.Filename)
}

// uploadDisk returns the disk temporary uploads live on.
func (lw *Livewire) uploadDisk(ctx context.Context) *storage.Disk {
	disk := storage.From(ctx)
	if name := lw.config.Uploads.Disk; name != "" {
		disk = disk.Disk(name)
	}

	return disk
}

// signPath signs a temporary upload's name so the browser can refer to it
// without being able to name someone else's, as TemporaryUploadedFile::signPath.
func (lw *Livewire) signPath(name string) string {
	return lw.uploadToken(name) + ":" + name
}

func (lw *Livewire) uploadToken(name string) string {
	mac := hmac.New(sha256.New, lw.key)
	mac.Write([]byte(name))

	return hex.EncodeToString(mac.Sum(nil))[:8]
}

// pathFromSigned verifies a signed upload name and returns the name.
func (lw *Livewire) pathFromSigned(signed string) (string, bool) {
	token, name, ok := strings.Cut(signed, ":")
	if !ok || name == "" || strings.ContainsAny(name, "/\\") || strings.Contains(name, "..") {
		return "", false
	}
	if !hmac.Equal([]byte(lw.uploadToken(name)), []byte(token)) {
		return "", false
	}

	return name, true
}

// hydrateUpload sets an upload property from its wire form.
func (lw *Livewire) hydrateUpload(target reflect.Value, value any) error {
	s, _ := value.(string)
	if target.Type() == uploadPtrType {
		if signed, ok := strings.CutPrefix(s, "livewire-file:"); ok {
			if name, ok := lw.pathFromSigned(signed); ok {
				target.Set(reflect.ValueOf(&TemporaryUpload{Filename: name, lw: lw}))

				return nil
			}
		}
		if existing, ok := value.(*TemporaryUpload); ok {
			target.Set(reflect.ValueOf(existing))

			return nil
		}
		target.Set(reflect.Zero(uploadPtrType))

		return nil
	}

	var uploads []*TemporaryUpload
	switch v := value.(type) {
	case []*TemporaryUpload:
		uploads = v
	case string:
		if list, ok := strings.CutPrefix(v, "livewire-files:"); ok {
			var signed []string
			if err := json.Unmarshal([]byte(list), &signed); err == nil {
				for _, s := range signed {
					if name, ok := lw.pathFromSigned(s); ok {
						uploads = append(uploads, &TemporaryUpload{Filename: name, lw: lw})
					}
				}
			}
		}
	}
	target.Set(reflect.ValueOf(uploads))

	return nil
}

// bindUploads gives the uploads in w's properties the request, so their
// validation.File methods can read the disk.
func bindUploads(ctx context.Context, w Wired) {
	state, err := stateValue(w)
	if err != nil {
		return
	}
	bindUploadsIn(ctx, state)
}

// bindUploadsIn binds the uploads anywhere below v, such as in a nested form
// struct.
func bindUploadsIn(ctx context.Context, v reflect.Value) {
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			return
		}
		if u, ok := v.Interface().(*TemporaryUpload); ok {
			u.ctx = ctx

			return
		}
		bindUploadsIn(ctx, v.Elem())
	case reflect.Struct:
		for _, p := range propsOf(v.Type()) {
			bindUploadsIn(ctx, v.FieldByIndex(p.Index))
		}
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			bindUploadsIn(ctx, v.Index(i))
		}
	case reflect.Map:
		iter := v.MapRange()
		for iter.Next() {
			bindUploadsIn(ctx, iter.Value())
		}
	}
}

// uploadAction runs the steps of an upload the browser drives, as
// WithFileUploads does.
func (lw *Livewire) uploadAction(r *web.Request, w Wired, method string, params []json.RawMessage) (any, error) {
	c := w.livewireComponent()
	arg := func(i int, into any) error {
		if i >= len(params) {
			return fmt.Errorf("livewire: %s is missing a parameter", method)
		}

		return json.Unmarshal(params[i], into)
	}
	var name string
	if err := arg(0, &name); err != nil {
		return nil, err
	}
	state, err := stateValue(w)
	if err != nil {
		return nil, err
	}
	first, _, _ := strings.Cut(name, ".")
	p, ok := findProp(state.Type(), first)
	if !ok {
		return nil, &PropertyNotFoundError{Property: first, Component: c.name}
	}
	if p.Locked {
		return nil, &LockedPropertyError{Property: first}
	}

	switch method {
	case "_startUpload":
		url, err := urls.TemporarySignedRoute(r, "livewire.upload-file", lw.config.Uploads.MaxUploadTime)
		if err != nil {
			return nil, err
		}
		c.Dispatch("upload:generatedSignedUrl", Params{"name": name, "url": url}).Self()

		return nil, nil

	case "_finishUpload":
		var signed []string
		var multiple bool
		appendTo := true
		if err := arg(1, &signed); err != nil {
			return nil, err
		}
		_ = arg(2, &multiple)
		if len(params) > 3 {
			_ = arg(3, &appendTo)
		}
		if lw.config.Uploads.Cleanup {
			lw.cleanupOldUploads(r)
		}
		var files []*TemporaryUpload
		for _, s := range signed {
			filename, ok := lw.pathFromSigned(s)
			if !ok {
				return nil, web.Errorf(http.StatusForbidden, "Invalid upload reference.")
			}
			files = append(files, &TemporaryUpload{Filename: filename, lw: lw, ctx: r})
		}
		if len(files) == 0 {
			return nil, errors.New("livewire: _finishUpload received no files")
		}
		filenames := make([]any, len(files))
		for i, f := range files {
			filenames[i] = f.Filename
		}
		c.Dispatch("upload:finished", Params{"name": name, "tmpFilenames": filenames}).Self()

		var value any
		target, _ := getPath(state, splitPath(name))
		isList := target.IsValid() && target.Type() == uploadSliceType
		switch {
		case multiple || isList:
			if appendTo || !multiple {
				if existing, ok := target.Interface().([]*TemporaryUpload); ok && target.IsValid() {
					files = append(slices.Clone(existing), files...)
				}
			}
			value = files
		default:
			value = files[0]
		}

		return nil, lw.setUploadProperty(r, w, state, name, value)

	case "_uploadErrored":
		var multiple bool
		_ = arg(2, &multiple)
		c.Dispatch("upload:errored", Params{"name": name}).Self()
		var raw *string
		_ = arg(1, &raw)
		if raw != nil && *raw != "" {
			replaced := *raw
			if multiple {
				replaced = strings.ReplaceAll(replaced, "files", name)
			} else {
				replaced = strings.ReplaceAll(replaced, "files.0", name)
			}
			var body struct {
				Errors map[string][]string `json:"errors"`
			}
			if json.Unmarshal([]byte(replaced), &body) == nil && len(body.Errors) > 0 {
				for _, field := range sortedKeys(body.Errors) {
					for _, m := range body.Errors[field] {
						c.AddError(field, m)
					}
				}

				return nil, &ValidationError{Errors: c.errors}
			}
		}
		c.AddError(name, fmt.Sprintf("The %s failed to upload.", name))

		return nil, &ValidationError{Errors: c.errors}

	case "_removeUpload":
		var filename string
		if err := arg(1, &filename); err != nil {
			return nil, err
		}
		target, ok := getPath(state, splitPath(name))
		if !ok {
			return nil, nil
		}
		switch v := target.Interface().(type) {
		case []*TemporaryUpload:
			kept := make([]*TemporaryUpload, 0, len(v))
			for _, u := range v {
				if u != nil && u.Filename == filename {
					_ = u.Delete(r)

					continue
				}
				kept = append(kept, u)
			}
			c.Dispatch("upload:removed", Params{"name": name, "tmpFilename": filename}).Self()

			return nil, lw.setUploadProperty(r, w, state, name, kept)
		case *TemporaryUpload:
			if v != nil && v.Filename == filename {
				_ = v.Delete(r)
				c.Dispatch("upload:removed", Params{"name": name, "tmpFilename": filename}).Self()

				return nil, lw.setUploadProperty(r, w, state, name, (*TemporaryUpload)(nil))
			}
		}
	}

	return nil, nil
}

// setUploadProperty sets an upload property with its hooks, as
// updateProperty does.
func (lw *Livewire) setUploadProperty(ctx context.Context, w Wired, state reflect.Value, name string, value any) error {
	segs := splitPath(name)
	p, _ := findProp(state.Type(), segs[0])
	finish, err := lw.updateProperty(ctx, w, state, p, segs, value)
	if err != nil {
		return err
	}

	return finish()
}

// cleanupOldUploads deletes temporary uploads older than a day.
func (lw *Livewire) cleanupOldUploads(ctx context.Context) {
	disk := lw.uploadDisk(ctx)
	cutoff := date.Now(ctx).Add(-24 * time.Hour)
	for file, err := range disk.Files(ctx, lw.config.Uploads.Directory) {
		if err != nil {
			return
		}
		modified, err := disk.LastModified(ctx, file)
		if err == nil && modified.Before(cutoff) {
			_ = disk.Delete(ctx, file)
		}
	}
}

// handleUpload stores files the browser uploads to a signed URL, as
// FileUploadController does.
func (lw *Livewire) handleUpload(r *web.Request) *web.Response {
	if !r.HasValidSignature() {
		return web.Abort(http.StatusUnauthorized)
	}
	input, err := r.Bind[struct {
		Files []*web.Upload `json:"files"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	failures := map[string][]string{}
	if len(input.Files) == 0 {
		failures["files"] = []string{"The files field is required."}
	}
	for i, f := range input.Files {
		field := fmt.Sprintf("files.%d", i)
		if f == nil {
			failures[field] = append(failures[field], fmt.Sprintf("The %s field is required.", field))

			continue
		}
		if max := int64(lw.config.Uploads.MaxSize); max > 0 && f.Size > max*1024 {
			failures[field] = append(failures[field], fmt.Sprintf("The %s field must not be greater than %d kilobytes.", field, max))
		}
	}
	if len(failures) > 0 {
		message := ""
		for _, field := range sortedKeys(failures) {
			message = failures[field][0]

			break
		}

		return web.JSON(map[string]any{"message": message, "errors": failures}).WithStatus(http.StatusUnprocessableEntity)
	}

	disk := lw.uploadDisk(r)
	paths := make([]string, 0, len(input.Files))
	for _, f := range input.Files {
		filename := randomString(40) + ".bin"
		file, err := f.Open()
		if err != nil {
			return web.Fail(err)
		}
		err = disk.WriteStream(r, lw.config.Uploads.Directory+"/"+filename, file)
		_ = file.Close()
		if err != nil {
			return web.Fail(err)
		}
		meta, _ := json.Marshal(uploadMeta{Name: f.Name, Type: f.ContentType(), Size: f.Size})
		if err := disk.Put(r, lw.config.Uploads.Directory+"/"+filename+".json", meta); err != nil {
			return web.Fail(err)
		}
		paths = append(paths, lw.signPath(filename))
	}

	return web.JSON(map[string]any{"paths": paths})
}

// handlePreview shows a temporary upload through a signed URL, as
// FilePreviewController does.
func (lw *Livewire) handlePreview(r *web.Request) *web.Response {
	if !r.HasValidSignature() {
		return web.Abort(http.StatusUnauthorized)
	}
	filename := r.PathValue("filename")
	if filename == "" || strings.ContainsAny(filename, "/\\") || strings.Contains(filename, "..") {
		return web.Abort(http.StatusNotFound)
	}
	u := &TemporaryUpload{Filename: filename, lw: lw, ctx: r}
	if !u.IsPreviewable() {
		return web.Abort(http.StatusNotFound)
	}
	disk := lw.uploadDisk(r)
	if missing, err := disk.Missing(r, u.Path()); err != nil || missing {
		return web.Abort(http.StatusNotFound)
	}
	body, err := disk.Get(r, u.Path())
	if err != nil {
		return web.Fail(err)
	}

	return web.Text(string(body)).
		WithHeader("Content-Type", u.ContentType()).
		WithHeader("Cache-Control", "private, max-age=1800")
}

// randomString returns n random letters and digits.
func randomString(n int) string {
	const letters = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	b := make([]byte, n)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = letters[int(b[i])%len(letters)]
	}

	return string(b)
}
