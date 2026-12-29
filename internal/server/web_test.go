package server

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"
)

func TestStaticAssetsHaveExplicitTypes(t *testing.T) {
	srv, _, _ := newTestServer(t)
	h := srv.Handler()

	assets := map[string]string{
		"/":                            "text/html",
		"/mark.svg":                    "image/svg+xml",
		"/favicon.svg":                 "image/svg+xml",
		"/favicon.ico":                 "image/x-icon",
		"/style.css":                   "text/css",
		"/styles/analytics.css":        "text/css",
		"/styles/script_text.css":      "text/css",
		"/styles/footage.css":          "text/css",
		"/styles/stage.css":            "text/css",
		"/styles/canvas.css":           "text/css",
		"/styles/canvas_guide.css":     "text/css",
		"/styles/components.css":       "text/css",
		"/styles/ui_select.css":        "text/css",
		"/styles/forms.css":            "text/css",
		"/styles/inspector.css":        "text/css",
		"/styles/nodes.css":            "text/css",
		"/styles/pages.css":            "text/css",
		"/styles/shell.css":            "text/css",
		"/styles/sidebar.css":          "text/css",
		"/styles/topbar.css":           "text/css",
		"/styles/video_card.css":       "text/css",
		"/styles/node_media.css":       "text/css",
		"/styles/canvas_dock.css":      "text/css",
		"/styles/studio_controls.css":  "text/css",
		"/styles/studio_frame.css":     "text/css",
		"/js/topbar.js":                "text/javascript",
		"/js/sidebar.js":               "text/javascript",
		"/js/video_card.js":            "text/javascript",
		"/js/canvas_dock.js":           "text/javascript",
		"/js/node_media.js":            "text/javascript",
		"/styles/create.css":           "text/css",
		"/styles/settings.css":         "text/css",
		"/js/places.js":                "text/javascript",
		"/js/view_create.js":           "text/javascript",
		"/js/sys_overview.js":          "text/javascript",
		"/js/connections_info.js":      "text/javascript",
		"/js/sys_vault.js":             "text/javascript",
		"/js/sys_integrations.js":      "text/javascript",
		"/js/sys_components.js":        "text/javascript",
		"/js/sys_programs.js":          "text/javascript",
		"/js/sys_storage_services.js":  "text/javascript",
		"/js/sys_setup.js":             "text/javascript",
		"/js/sys_support.js":           "text/javascript",
		"/js/first_run.js":             "text/javascript",
		"/js/first_run_material.js":    "text/javascript",
		"/js/sys_build_desktop.js":     "text/javascript",
		"/js/sys_build.js":             "text/javascript",
		"/js/sys_updates.js":           "text/javascript",
		"/styles/sys_build.css":        "text/css",
		"/styles/sys_setup.css":        "text/css",
		"/styles/first_run.css":        "text/css",
		"/styles/sys_support.css":      "text/css",
		"/fonts/onest.ttf":             "font/ttf",
		"/fonts/OFL.txt":               "text/plain",
		"/styles/studio.css":           "text/css",
		"/styles/studio_allocator.css": "text/css",
		"/styles/missions.css":         "text/css",
		"/styles/passport.css":         "text/css",
		"/styles/mission_nodes.css":    "text/css",
		"/styles/studio_shell.css":     "text/css",
		"/styles/studio_sources.css":   "text/css",
		"/styles/video_form.css":       "text/css",
		"/styles/brand_form.css":       "text/css",
		"/styles/studio_u2.css":        "text/css",
		"/styles/studio_scout.css":     "text/css",
		"/styles/studio_u3.css":        "text/css",
		"/styles/studio_media.css":     "text/css",
		"/styles/studio_dist.css":      "text/css",
		"/styles/system.css":           "text/css",
		"/styles/views_system.css":     "text/css",
		"/styles/tokens.css":           "text/css",
		"/styles/views.css":            "text/css",
		"/js/api.js":                   "text/javascript",
		"/js/calendar.js":              "text/javascript",
		"/js/canvas_activity.js":       "text/javascript",
		"/js/canvas_engine.js":         "text/javascript",
		"/js/canvas_graph.js":          "text/javascript",
		"/js/canvas_guide.js":          "text/javascript",
		"/js/canvas_issues.js":         "text/javascript",
		"/js/canvas_layout.js":         "text/javascript",
		"/js/canvas_nodes.js":          "text/javascript",
		"/js/canvas_lanes.js":          "text/javascript",
		"/js/canvas_tracker.js":        "text/javascript",
		"/js/canvas_view.js":           "text/javascript",
		"/js/canvas_wires.js":          "text/javascript",
		"/js/charts.js":                "text/javascript",
		"/js/controls.js":              "text/javascript",
		"/js/delivery.js":              "text/javascript",
		"/js/economics.js":             "text/javascript",
		"/js/editor.js":                "text/javascript",
		"/js/forms.js":                 "text/javascript",
		"/js/missions_kit.js":          "text/javascript",
		"/js/passport_card.js":         "text/javascript",
		"/js/ban_recovery.js":          "text/javascript",
		"/js/mission_nodes.js":         "text/javascript",
		"/js/i18n_labels.js":           "text/javascript",
		"/js/integrations_field.js":    "text/javascript",
		"/js/sys_model.js":             "text/javascript",
		"/js/services_media.js":        "text/javascript",
		"/js/services_social.js":       "text/javascript",
		"/js/services_copies.js":       "text/javascript",
		"/js/integrations_form.js":     "text/javascript",
		"/js/telegram.js":              "text/javascript",
		"/js/telegram_link.js":         "text/javascript",
		"/styles/telegram.css":         "text/css",
		"/js/icons.js":                 "text/javascript",
		"/js/inspector.js":             "text/javascript",
		"/js/inspector_channels.js":    "text/javascript",
		"/js/inspector_forms.js":       "text/javascript",
		"/js/inspector_phone.js":       "text/javascript",
		"/js/page_kit.js":              "text/javascript",
		"/js/palette.js":               "text/javascript",
		"/js/gallery.js":               "text/javascript",
		"/styles/interact.css":         "text/css",
		"/js/inspector_topic.js":       "text/javascript",
		"/js/inspector_sources.js":     "text/javascript",
		"/js/inspector_stages.js":      "text/javascript",
		"/js/inspector_scout.js":       "text/javascript",
		"/js/live.js":                  "text/javascript",
		"/js/media.js":                 "text/javascript",
		"/js/policy.js":                "text/javascript",
		"/js/publisher.js":             "text/javascript",
		"/js/shell.js":                 "text/javascript",
		"/js/shots.js":                 "text/javascript",
		"/js/studio.js":                "text/javascript",
		"/js/studio_passport.js":       "text/javascript",
		"/js/studio_kit.js":            "text/javascript",
		"/js/studio_allocator.js":      "text/javascript",
		"/js/studio_quota.js":          "text/javascript",
		"/js/studio_shell.js":          "text/javascript",
		"/js/studio_sources.js":        "text/javascript",
		"/js/ui_combobox.js":           "text/javascript",
		"/js/brand_context.js":         "text/javascript",
		"/js/brand_form.js":            "text/javascript",
		"/js/research.js":              "text/javascript",
		"/styles/research.css":         "text/css",
		"/styles/studio_verdict.css":   "text/css",
		"/styles/format_results.css":   "text/css",
		"/styles/ux_mode.css":          "text/css",
		"/styles/video_review.css":     "text/css",
		"/styles/ux_studios.css":       "text/css",
		"/js/readiness.js":             "text/javascript",
		"/js/ux_errors.js":             "text/javascript",
		"/js/ux_mode.js":               "text/javascript",
		"/js/video_versions.js":        "text/javascript",
		"/js/video_review_edit.js":     "text/javascript",
		"/js/video_review.js":          "text/javascript",
		"/js/video_review_text.js":     "text/javascript",
		"/js/video_review_notes.js":    "text/javascript",
		"/js/video_review_wave.js":     "text/javascript",
		"/js/creation_choice.js":       "text/javascript",
		"/js/schedule.js":              "text/javascript",
		"/js/spend_center.js":          "text/javascript",
		"/js/cover_studio.js":          "text/javascript",
		"/js/publish_preview.js":       "text/javascript",
		"/js/story_reorder.js":         "text/javascript",
		"/js/video_form.js":            "text/javascript",
		"/js/source_state.js":          "text/javascript",
		"/js/script_state.js":          "text/javascript",
		"/js/script_text.js":           "text/javascript",
		"/js/footage_rights.js":        "text/javascript",
		"/js/footage_report.js":        "text/javascript",
		"/js/script_scene.js":          "text/javascript",
		"/js/stage_graphic.js":         "text/javascript",
		"/js/stage_editor.js":          "text/javascript",
		"/js/illustration.js":          "text/javascript",
		"/js/studio_script_input.js":   "text/javascript",
		"/js/inspector_script.js":      "text/javascript",
		"/styles/studio_script.css":    "text/css",
		"/js/scout_filter.js":          "text/javascript",
		"/js/studio_scout_modal.js":    "text/javascript",
		"/js/studio_scout_card.js":     "text/javascript",
		"/js/studio_scout_pick.js":     "text/javascript",
		"/js/studio_scout_bar.js":      "text/javascript",
		"/js/studio_scout.js":          "text/javascript",
		"/js/studio_script_editor.js":  "text/javascript",
		"/js/studio_script.js":         "text/javascript",
		"/js/studio_tts.js":            "text/javascript",
		"/js/studio_voice_lines.js":    "text/javascript",
		"/js/studio_voice_speech.js":   "text/javascript",
		"/js/studio_montage_check.js":  "text/javascript",
		"/styles/studio_voice.css":     "text/css",
		"/js/studio_render_assets.js":  "text/javascript",
		"/js/studio_mascot.js":         "text/javascript",
		"/js/art_library.js":           "text/javascript",
		"/js/producer_insights.js":     "text/javascript",
		"/js/producer_trials.js":       "text/javascript",
		"/js/producer_plan.js":         "text/javascript",
		"/js/producer_review.js":       "text/javascript",
		"/js/art_order.js":             "text/javascript",
		"/js/art_order_set.js":         "text/javascript",
		"/styles/art_order.css":        "text/css",
		"/styles/art_library.css":      "text/css",
		"/styles/mascot.css":           "text/css",
		"/js/studio_audio_rights.js":   "text/javascript",
		"/styles/audio_rights.css":     "text/css",
		"/js/studio_render_preview.js": "text/javascript",
		"/js/studio_render.js":         "text/javascript",
		"/js/studio_qc.js":             "text/javascript",
		"/js/studio_verdict.js":        "text/javascript",
		"/js/format_results.js":        "text/javascript",
		"/js/studio_channel.js":        "text/javascript",
		"/js/studio_phone_wizard.js":   "text/javascript",
		"/js/studio_phone.js":          "text/javascript",
		"/js/studio_analytics.js":      "text/javascript",
		"/js/theme.js":                 "text/javascript",
		"/js/ui_select.js":             "text/javascript",
		"/js/view_analytics.js":        "text/javascript",
		"/js/view_system.js":           "text/javascript",
		"/js/view_videos.js":           "text/javascript",
	}
	for path, ctype := range assets {
		rec := do(t, h, "GET", path, nil, nil)
		if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), ctype) {
			t.Errorf("%s: code=%d type=%q (want %q)", path, rec.Code, rec.Header().Get("Content-Type"), ctype)
		}
		if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("%s: X-Content-Type-Options=%q, want nosniff", path, got)
		}
		if got := rec.Header().Get("Cache-Control"); got != "no-store" {
			t.Errorf("%s: Cache-Control=%q, want no-store", path, got)
		}
		csp := rec.Header().Get("Content-Security-Policy")
		for _, directive := range []string{
			"default-src 'self'",
			"img-src 'self' data:",
			"media-src 'self' blob:",
			"style-src 'self'",
			"script-src 'self'",
			"connect-src 'self' ipc: http://ipc.localhost https://ipc.localhost",
			"frame-ancestors 'none'",
		} {
			if !strings.Contains(csp, directive) {
				t.Errorf("%s: CSP %q missing %q", path, csp, directive)
			}
		}
	}

	body := do(t, h, "GET", "/", nil, nil).Body.String()
	if !strings.Contains(body, "Frankenstein") {
		t.Error("index.html not embedded")
	}
	for _, required := range []string{`id="toolbar"`, `id="theme"`, `id="pilot"`, `id="brand-filter"`, `href="/favicon.svg"`, `href="/favicon.ico"`} {
		if !strings.Contains(body, required) {
			t.Errorf("index.html missing %s", required)
		}
	}
	for _, view := range []string{"videos", "analytics", "canvas", "system"} {
		if !strings.Contains(body, `data-view="`+view+`"`) || !strings.Contains(body, `id="view-`+view+`"`) {
			t.Errorf("Workbench must expose the %q mode", view)
		}
	}
	if n := strings.Count(body, `data-view="`); n != 4 {
		t.Errorf("Workbench must have exactly 4 modes, got %d", n)
	}
	// Every module on the page is checked above, so a new file cannot ship without a MIME type.
	for _, src := range regexp.MustCompile(`(?:src|href)="(/(?:js|styles)/[^"]+)"`).FindAllStringSubmatch(body, -1) {
		if _, ok := assets[src[1]]; !ok {
			t.Errorf("%s is loaded by index.html but not covered by this test", src[1])
		}
	}
	for _, forbidden := range []string{"<script>", "<style", "onclick="} {
		if strings.Contains(body, forbidden) {
			t.Errorf("index.html violates CSP with inline %q", forbidden)
		}
	}
}

// One file, one responsibility: the hard ceiling of CLAUDE.md applies to the embedded UI as well.
func TestWebFilesStaySmall(t *testing.T) {
	err := fs.WalkDir(webFS, "web", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, err := webFS.ReadFile(path)
		if n := strings.Count(string(raw), "\n"); n > 400 && !strings.HasSuffix(path, ".ttf") {
			t.Errorf("%s has %d lines, limit is 400", path, n)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}
