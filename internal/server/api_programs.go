package server

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"slices"
	"strings"

	"farms/internal/config"
	"farms/internal/connect"
	"farms/internal/devices"
	"farms/internal/doctor"
	"farms/internal/programs"
)

// programProblem starts every newly chosen program once. The farm keeps the previous path when the new one is of no use.
func (s *Server) programProblem(ctx context.Context, next config.Config, changes map[string]string) error {
	for _, key := range sortedKeys(changes) {
		if !programs.Known(key) || changes[key] == "" {
			continue
		}
		if err := s.checkProgram(ctx, next, key); err != nil {
			return err
		}
	}
	model, backend := changes["WHISPER_CPP_MODEL"], changes["WHISPER_BACKEND"]
	if model == "" && backend != config.WhisperBackendVulkan {
		return nil
	}
	whisper, err := next.Whisper()
	if err != nil {
		return inWords(err)
	}
	if whisper.PinnedModelSHA256(s.opts.Root) == "" {
		return errors.New("цієї моделі немає в переліку перевірених. Покладіть ggml-small.bin у папку tools\\models\\whisper і залиште поле порожнім")
	}
	if backend == "" && doctor.ResolveWhisperCpp(s.opts.Root, whisper.Binary) == "" {
		return nil // the model alone waits for its program
	}
	if check, err := doctor.Recheck(ctx, doctor.DefaultDepsForRoot(s.opts.Root), s.opts.Root, next, "whisper:vulkan"); err != nil || check.Status != doctor.StatusOK {
		return errors.New("для відеокарти потрібні whisper-cli.exe і модель ggml-small.bin, яка пройшла звірку. Поки їх немає, мову розпізнає звичайний рушій")
	}
	return nil
}

func (s *Server) checkProgram(ctx context.Context, cfg config.Config, key string) error {
	if _, err := programs.Check(ctx, s.opts.Root, key, cfg.Value(key)); err != nil {
		return err
	}
	if key == "SINGBOX_PATH" {
		return devices.CheckSingBox(ctx, s.opts.Root, programs.Resolve(s.opts.Root, key, cfg.Value(key)))
	}
	return nil
}

// recheckProgram adds to the answer of Doctor what only a real start tells: the right program and our settings.
func (s *Server) recheckProgram(ctx context.Context, cfg config.Config, check doctor.Check) doctor.Check {
	keys := integrationKeys[check.Name]
	if len(keys) != 1 || !programs.Known(keys[0]) || check.Status != doctor.StatusOK {
		return check
	}
	if err := s.checkProgram(ctx, cfg, keys[0]); err != nil {
		check.Status, check.Detail = doctor.StatusWARN, err.Error()
	}
	return check
}

// programsFor lists the copies of a program on this computer.
func (s *Server) programsFor(key string) chooser {
	return chooser{key, func(context.Context, config.Config) ([]connect.Option, connect.Result, map[string]string) {
		var out []connect.Option
		for _, found := range programs.Find(s.opts.Root, key) {
			out = append(out, connect.Option{Value: found.Path, Label: found.Path, Note: found.Where})
		}
		if len(out) == 0 {
			return nil, connect.Result{Kind: connect.Setting, Detail: "На цьому комп’ютері програми не знайдено. Завантажте її за посиланням вище, розпакуйте і виберіть файл"}, nil
		}
		return out, connect.Result{Kind: connect.OK}, nil
	}}
}

type pickAsk struct {
	Kind  string // exe, file or folder
	Title string
	Start string // the present value
}

// handleIntegrationsPick opens the window of Windows for a file or a folder. The answer only fills the field of the form.
func (s *Server) handleIntegrationsPick(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Field string `json:"field"`
		Value string `json:"value"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	meta, ok := fieldMeta(body.Field)
	if !ok || meta.Pick == "" {
		writeErr(w, http.StatusBadRequest, errors.New("для цього поля немає вибору файла"))
		return
	}
	start := strings.TrimSpace(body.Value)
	if start != "" && !filepath.IsAbs(start) {
		start = filepath.Join(s.opts.Root, start)
	}
	file, err := s.desk.pick(r.Context(), pickAsk{Kind: meta.Pick, Title: meta.Label, Start: start})
	if err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"field": body.Field, "path": file})
}

func fieldOf(module, wanted string) string {
	keys := integrationKeys[module]
	if slices.Contains(keys, wanted) {
		return wanted
	}
	for _, key := range keys {
		if programs.Known(key) {
			return key
		}
	}
	return ""
}
