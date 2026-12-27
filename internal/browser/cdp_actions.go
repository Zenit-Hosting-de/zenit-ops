package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// DOMSnapshot collects visible headings, interactive elements with smart unique CSS selectors,
// and a compact text preview bounded by maxChars (default 4000).
func (m *Manager) DOMSnapshot(ctx context.Context, maxChars int) (DOMSnapshot, error) {
	if maxChars <= 0 {
		maxChars = defaultMaxSnapChars
	}

	script := fmt.Sprintf(`(() => {
		const maxChars = %d;
		const cssEscape = (v) => {
			if (window.CSS && typeof window.CSS.escape === 'function') return window.CSS.escape(v);
			return String(v).replace(/([!"#$%%&'()*+,.\/:;<=>?@[\\\]^`+"`"+`{|}~])/g, '\\$1');
		};
		const isVisible = (el) => {
			if (!el || el.nodeType !== 1) return false;
			const st = window.getComputedStyle(el);
			if (!st || st.display === 'none' || st.visibility === 'hidden' || parseFloat(st.opacity) === 0) return false;
			const rect = el.getBoundingClientRect();
			return rect.width > 0 || rect.height > 0 || el.offsetParent !== null;
		};
		const cleanText = (s, maxLen) => {
			const t = String(s || '').replace(/\s+/g, ' ').trim();
			return t.length > maxLen ? t.slice(0, maxLen - 1) + '…' : t;
		};
		const isUnique = (sel) => {
			try { return document.querySelectorAll(sel).length === 1; } catch { return false; }
		};
		const attrVal = (v) => String(v).replace(/\\/g, '\\\\').replace(/"/g, '\\"');
		const buildSelector = (el) => {
			if (el.id) {
				const idSel = '#' + cssEscape(el.id);
				if (isUnique(idSel)) return idSel;
			}
			const tag = el.tagName.toLowerCase();
			for (const attr of ['data-testid', 'data-cy', 'data-test', 'name', 'aria-label', 'placeholder']) {
				const val = el.getAttribute(attr);
				if (val && val.length <= 80) {
					const s = tag + '[' + attr + '="' + attrVal(val) + '"]';
					if (isUnique(s)) return s;
				}
			}
			const parts = [];
			let cur = el;
			while (cur && cur.nodeType === 1 && cur.tagName !== 'HTML') {
				if (cur.id) {
					const idSel = '#' + cssEscape(cur.id);
					if (isUnique(idSel)) {
						parts.unshift(idSel);
						break;
					}
				}
				const curTag = cur.tagName.toLowerCase();
				let idx = 1;
				let sib = cur.previousElementSibling;
				while (sib) {
					if (sib.tagName === cur.tagName) idx++;
					sib = sib.previousElementSibling;
				}
				const part = curTag + ':nth-of-type(' + idx + ')';
				parts.unshift(part);
				const candidate = parts.join(' > ');
				if (isUnique(candidate)) return candidate;
				cur = cur.parentElement;
			}
			return parts.join(' > ') || tag;
		};

		const headings = [];
		const seenHeadings = new Set();
		for (const h of document.querySelectorAll('h1, h2, h3, h4, [role="heading"]')) {
			if (!isVisible(h)) continue;
			const txt = cleanText(h.innerText || h.textContent, 160);
			if (txt && !seenHeadings.has(txt)) {
				seenHeadings.add(txt);
				headings.push(txt);
				if (headings.length >= 40) break;
			}
		}

		const interactiveNodes = document.querySelectorAll('a, button, input, select, textarea, [role="button"], [role="link"]');
		const elements = [];
		let totalVisible = 0;
		for (const el of interactiveNodes) {
			if (!isVisible(el)) continue;
			totalVisible++;
			if (elements.length >= 120) continue;
			const tag = el.tagName.toLowerCase();
			let txt = cleanText(el.innerText || el.textContent || '', 120);
			if (!txt && (tag === 'input' || tag === 'textarea')) {
				txt = cleanText(el.value || '', 80);
			}
			elements.push({
				tag,
				role: el.getAttribute('role') || '',
				text: txt,
				selector: buildSelector(el),
				type: el.getAttribute('type') || '',
				name: el.getAttribute('name') || '',
				href: tag === 'a' ? (el.getAttribute('href') || '') : '',
				placeholder: el.getAttribute('placeholder') || '',
				ariaLabel: el.getAttribute('aria-label') || ''
			});
		}

		const rawText = (document.body && (document.body.innerText || document.body.textContent)) || '';
		const normalizedText = rawText.replace(/[ \t]+/g, ' ').replace(/\n{3,}/g, '\n\n').trim();
		const textPreview = normalizedText.length > maxChars ? normalizedText.slice(0, maxChars) : normalizedText;

		return {
			url: location.href,
			title: document.title || '',
			headings,
			elements,
			textPreview,
			elementCount: totalVisible
		};
	})()`, maxChars)

	val, err := m.Eval(ctx, script)
	if err != nil {
		return DOMSnapshot{}, fmt.Errorf("dom snapshot failed: %w", err)
	}

	raw, err := json.Marshal(val)
	if err != nil {
		return DOMSnapshot{}, fmt.Errorf("marshal dom snapshot: %w", err)
	}

	var snap DOMSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return DOMSnapshot{}, fmt.Errorf("unmarshal dom snapshot: %w", err)
	}
	if snap.Headings == nil {
		snap.Headings = []string{}
	}
	if snap.Elements == nil {
		snap.Elements = []InteractiveElement{}
	}

	m.stateMu.Lock()
	if snap.URL != "" {
		m.currentURL = snap.URL
	}
	m.title = snap.Title
	m.stateMu.Unlock()

	return snap, nil
}

// Click finds an element by CSS selector first, falling back to visible text matching on clickable elements,
// scrolls it into view, clicks it, and returns a human-readable description of the clicked element.
func (m *Manager) Click(ctx context.Context, selectorOrText string) (string, error) {
	target := strings.TrimSpace(selectorOrText)
	if target == "" {
		return "", errors.New("click target must not be empty")
	}

	targetJSON, _ := json.Marshal(target)
	script := fmt.Sprintf(`(() => {
		const target = %s;
		const isVisible = (el) => {
			if (!el || el.nodeType !== 1) return false;
			const st = window.getComputedStyle(el);
			if (!st || st.display === 'none' || st.visibility === 'hidden' || parseFloat(st.opacity) === 0) return false;
			const rect = el.getBoundingClientRect();
			return rect.width > 0 || rect.height > 0 || el.offsetParent !== null;
		};
		const norm = (s) => String(s || '').replace(/\s+/g, ' ').trim();
		const lower = target.toLowerCase();

		let el = null;
		try {
			el = document.querySelector(target);
		} catch (_) {
			el = null;
		}

		if (!el) {
			const clickables = Array.from(document.querySelectorAll('button, a, [role="button"], [role="link"], input[type="submit"], input[type="button"], label, summary, [onclick]'))
				.filter(isVisible);
			const getLabel = (node) => norm(node.innerText || node.textContent || node.value || node.getAttribute('aria-label') || node.getAttribute('title') || '');
			el = clickables.find(n => getLabel(n).toLowerCase() === lower)
				|| clickables.find(n => getLabel(n).toLowerCase().includes(lower));
		}

		if (!el) {
			return { ok: false, error: 'element not found for selector or text: ' + target };
		}
		if (el.disabled) {
			return { ok: false, error: 'element is disabled: ' + target };
		}

		el.scrollIntoView({ block: 'center', inline: 'center', behavior: 'instant' });
		if (typeof el.focus === 'function') {
			try { el.focus(); } catch (_) {}
		}
		el.click();

		const tag = el.tagName.toLowerCase();
		const idPart = el.id ? '#' + el.id : '';
		const label = norm(el.innerText || el.textContent || el.value || el.getAttribute('aria-label') || '').slice(0, 80);
		return {
			ok: true,
			description: label ? (tag + idPart + ' ("' + label + '")') : (tag + idPart),
			url: location.href,
			title: document.title || ''
		};
	})()`, string(targetJSON))

	val, err := m.Eval(ctx, script)
	if err != nil {
		return "", fmt.Errorf("click eval failed: %w", err)
	}

	mp, ok := val.(map[string]any)
	if !ok {
		return "", errors.New("unexpected click evaluation response")
	}
	if okFlag, _ := mp["ok"].(bool); !okFlag {
		errMsg, _ := mp["error"].(string)
		if errMsg == "" {
			errMsg = fmt.Sprintf("click failed for %q", target)
		}
		return "", errors.New(errMsg)
	}

	// Allow immediate click handlers / microtasks to settle.
	timer := time.NewTimer(100 * time.Millisecond)
	select {
	case <-timer.C:
	case <-ctx.Done():
		timer.Stop()
		return "", ctx.Err()
	}
	m.waitPendingErrorBodies(ctx, 200*time.Millisecond)

	if u, ok := mp["url"].(string); ok && u != "" {
		m.stateMu.Lock()
		m.currentURL = u
		if t, ok := mp["title"].(string); ok {
			m.title = t
		}
		m.stateMu.Unlock()
	}

	desc, _ := mp["description"].(string)
	return desc, nil
}

// Type finds an input, textarea, or contenteditable element by CSS selector, placeholder,
// aria-label, name, or label text, sets its value using the native value setter so Angular/React/Vue
// detect the update, and dispatches input + change events.
func (m *Manager) Type(ctx context.Context, selector, text string, clearFirst bool) error {
	target := strings.TrimSpace(selector)
	if target == "" {
		return errors.New("type target selector must not be empty")
	}

	targetJSON, _ := json.Marshal(target)
	textJSON, _ := json.Marshal(text)
	script := fmt.Sprintf(`(() => {
		const target = %s;
		const text = %s;
		const clearFirst = %t;
		const lower = target.toLowerCase();
		const norm = (s) => String(s || '').replace(/\s+/g, ' ').trim().toLowerCase();

		let el = null;
		try {
			el = document.querySelector(target);
		} catch (_) {
			el = null;
		}

		if (!el) {
			const inputs = Array.from(document.querySelectorAll('input, textarea, select, [contenteditable="true"], [role="textbox"]'));
			el = inputs.find(n =>
				norm(n.getAttribute('placeholder')) === lower ||
				norm(n.getAttribute('aria-label')) === lower ||
				norm(n.getAttribute('name')) === lower ||
				norm(n.id) === lower
			) || inputs.find(n =>
				norm(n.getAttribute('placeholder')).includes(lower) ||
				norm(n.getAttribute('aria-label')).includes(lower) ||
				norm(n.getAttribute('name')).includes(lower)
			);
			if (!el) {
				for (const lbl of document.querySelectorAll('label')) {
					if (norm(lbl.textContent).includes(lower)) {
						if (lbl.htmlFor) {
							el = document.getElementById(lbl.htmlFor);
						} else {
							el = lbl.querySelector('input, textarea, select');
						}
						if (el) break;
					}
				}
			}
		}

		if (!el) {
			return { ok: false, error: 'input element not found: ' + target };
		}

		el.scrollIntoView({ block: 'center', inline: 'center', behavior: 'instant' });
		if (typeof el.focus === 'function') {
			el.focus();
		}

		if (el.isContentEditable) {
			el.textContent = clearFirst ? text : ((el.textContent || '') + text);
		} else {
			const nextVal = clearFirst ? text : (String(el.value || '') + text);
			const proto = el.tagName === 'TEXTAREA'
				? window.HTMLTextAreaElement.prototype
				: el.tagName === 'SELECT'
					? window.HTMLSelectElement.prototype
					: window.HTMLInputElement.prototype;
			const desc = proto ? Object.getOwnPropertyDescriptor(proto, 'value') : null;
			if (desc && typeof desc.set === 'function') {
				desc.set.call(el, nextVal);
			} else {
				el.value = nextVal;
			}
		}

		el.dispatchEvent(new Event('input', { bubbles: true, cancelable: true }));
		el.dispatchEvent(new Event('change', { bubbles: true, cancelable: true }));
		return { ok: true };
	})()`, string(targetJSON), string(textJSON), clearFirst)

	val, err := m.Eval(ctx, script)
	if err != nil {
		return fmt.Errorf("type eval failed: %w", err)
	}
	mp, ok := val.(map[string]any)
	if !ok {
		return errors.New("unexpected type evaluation response")
	}
	if okFlag, _ := mp["ok"].(bool); !okFlag {
		errMsg, _ := mp["error"].(string)
		if errMsg == "" {
			errMsg = fmt.Sprintf("type failed for %q", target)
		}
		return errors.New(errMsg)
	}
	return nil
}

// PressKey optionally focuses selector and dispatches a real keyboard press (keyDown + keyUp) via CDP Input.dispatchKeyEvent.
// Supports named keys (Enter, Escape, Tab, Backspace, Delete, Space, ArrowUp/Down/Left/Right, Home, End, PageUp, PageDown, F1-F12),
// single characters, and modifier combinations such as "Control+a", "Shift+Tab", "Ctrl+Enter", or "Meta+k".
func (m *Manager) PressKey(ctx context.Context, selector, key string) error {
	rawKey := strings.TrimSpace(key)
	if rawKey == "" && key == " " {
		rawKey = " "
	}
	if rawKey == "" {
		return errors.New("press_key requires a non-empty key")
	}

	sess, err := m.ensureSession(ctx)
	if err != nil {
		return err
	}

	if sel := strings.TrimSpace(selector); sel != "" {
		selJSON, _ := json.Marshal(sel)
		focusScript := fmt.Sprintf(`(() => {
			const target = %s;
			let el = null;
			try { el = document.querySelector(target); } catch (_) { el = null; }
			if (!el) {
				const lower = target.toLowerCase();
				const norm = (s) => String(s || '').replace(/\s+/g, ' ').trim().toLowerCase();
				const nodes = Array.from(document.querySelectorAll('input, textarea, select, button, a, [tabindex], [contenteditable="true"]'));
				el = nodes.find(n =>
					norm(n.getAttribute('placeholder')) === lower ||
					norm(n.getAttribute('aria-label')) === lower ||
					norm(n.getAttribute('name')) === lower ||
					norm(n.id) === lower
				);
			}
			if (!el) return { ok: false, error: 'element not found to focus: ' + target };
			el.scrollIntoView({ block: 'center', inline: 'center', behavior: 'instant' });
			if (typeof el.focus === 'function') el.focus();
			return { ok: true };
		})()`, string(selJSON))
		val, evalErr := m.Eval(ctx, focusScript)
		if evalErr != nil {
			return fmt.Errorf("press_key focus failed: %w", evalErr)
		}
		if mp, ok := val.(map[string]any); ok {
			if okFlag, _ := mp["ok"].(bool); !okFlag {
				errMsg, _ := mp["error"].(string)
				if errMsg == "" {
					errMsg = fmt.Sprintf("focus failed for %q", sel)
				}
				return errors.New(errMsg)
			}
		}
	}

	spec := parseCDPKeySpec(rawKey)
	downParams := map[string]any{
		"type":      "keyDown",
		"key":       spec.key,
		"code":      spec.code,
		"modifiers": spec.modifiers,
	}
	if spec.vk > 0 {
		downParams["windowsVirtualKeyCode"] = spec.vk
		downParams["nativeVirtualKeyCode"] = spec.vk
	}
	// Only send text when no non-Shift modifier (Alt/Ctrl/Meta) is active.
	if spec.text != "" && (spec.modifiers&(1|2|4)) == 0 {
		downParams["text"] = spec.text
		downParams["unmodifiedText"] = spec.text
	}
	if _, err := sess.call(ctx, "Input.dispatchKeyEvent", downParams); err != nil {
		return fmt.Errorf("press_key keyDown failed: %w", err)
	}

	upParams := map[string]any{
		"type":      "keyUp",
		"key":       spec.key,
		"code":      spec.code,
		"modifiers": spec.modifiers,
	}
	if spec.vk > 0 {
		upParams["windowsVirtualKeyCode"] = spec.vk
		upParams["nativeVirtualKeyCode"] = spec.vk
	}
	if _, err := sess.call(ctx, "Input.dispatchKeyEvent", upParams); err != nil {
		return fmt.Errorf("press_key keyUp failed: %w", err)
	}

	timer := time.NewTimer(60 * time.Millisecond)
	select {
	case <-timer.C:
	case <-ctx.Done():
		timer.Stop()
		return ctx.Err()
	}
	m.waitPendingErrorBodies(ctx, 200*time.Millisecond)
	return nil
}

type cdpKeySpec struct {
	key       string
	code      string
	text      string
	vk        int
	modifiers int
}

func parseCDPKeySpec(raw string) cdpKeySpec {
	var mods int
	mainKey := raw
	if len(raw) > 1 && strings.Contains(raw, "+") {
		parts := strings.Split(raw, "+")
		if len(parts) > 1 {
			mainKey = parts[len(parts)-1]
			for _, p := range parts[:len(parts)-1] {
				switch strings.ToLower(strings.TrimSpace(p)) {
				case "alt", "option":
					mods |= 1
				case "ctrl", "control":
					mods |= 2
				case "meta", "cmd", "command", "super":
					mods |= 4
				case "shift":
					mods |= 8
				}
			}
		}
	}

	lower := strings.ToLower(strings.TrimSpace(mainKey))
	if mainKey == " " {
		lower = "space"
	}
	switch lower {
	case "enter", "return":
		return cdpKeySpec{key: "Enter", code: "Enter", text: "\r", vk: 13, modifiers: mods}
	case "tab":
		return cdpKeySpec{key: "Tab", code: "Tab", vk: 9, modifiers: mods}
	case "escape", "esc":
		return cdpKeySpec{key: "Escape", code: "Escape", vk: 27, modifiers: mods}
	case "backspace":
		return cdpKeySpec{key: "Backspace", code: "Backspace", vk: 8, modifiers: mods}
	case "delete", "del":
		return cdpKeySpec{key: "Delete", code: "Delete", vk: 46, modifiers: mods}
	case "space":
		return cdpKeySpec{key: " ", code: "Space", text: " ", vk: 32, modifiers: mods}
	case "arrowup", "up":
		return cdpKeySpec{key: "ArrowUp", code: "ArrowUp", vk: 38, modifiers: mods}
	case "arrowdown", "down":
		return cdpKeySpec{key: "ArrowDown", code: "ArrowDown", vk: 40, modifiers: mods}
	case "arrowleft", "left":
		return cdpKeySpec{key: "ArrowLeft", code: "ArrowLeft", vk: 37, modifiers: mods}
	case "arrowright", "right":
		return cdpKeySpec{key: "ArrowRight", code: "ArrowRight", vk: 39, modifiers: mods}
	case "home":
		return cdpKeySpec{key: "Home", code: "Home", vk: 36, modifiers: mods}
	case "end":
		return cdpKeySpec{key: "End", code: "End", vk: 35, modifiers: mods}
	case "pageup":
		return cdpKeySpec{key: "PageUp", code: "PageUp", vk: 33, modifiers: mods}
	case "pagedown":
		return cdpKeySpec{key: "PageDown", code: "PageDown", vk: 34, modifiers: mods}
	}

	if strings.HasPrefix(lower, "f") && len(lower) >= 2 && len(lower) <= 3 {
		if n, err := strconv.Atoi(lower[1:]); err == nil && n >= 1 && n <= 12 {
			fName := fmt.Sprintf("F%d", n)
			return cdpKeySpec{key: fName, code: fName, vk: 111 + n, modifiers: mods}
		}
	}

	runes := []rune(mainKey)
	if len(runes) == 1 {
		r := runes[0]
		spec := cdpKeySpec{key: mainKey, text: mainKey, modifiers: mods}
		switch {
		case r >= 'a' && r <= 'z':
			upper := r - 'a' + 'A'
			spec.code = "Key" + string(upper)
			spec.vk = int(upper)
		case r >= 'A' && r <= 'Z':
			spec.code = "Key" + string(r)
			spec.vk = int(r)
			spec.modifiers |= 8
		case r >= '0' && r <= '9':
			spec.code = "Digit" + string(r)
			spec.vk = int(r)
		}
		return spec
	}

	return cdpKeySpec{key: mainKey, code: mainKey, modifiers: mods}
}

// Hover scrolls an element (matched by CSS selector or visible text) into view and moves the mouse
// cursor to its center via CDP Input.dispatchMouseEvent, triggering CSS :hover and mouseenter/mouseover events.
func (m *Manager) Hover(ctx context.Context, selectorOrText string) (string, error) {
	target := strings.TrimSpace(selectorOrText)
	if target == "" {
		return "", errors.New("hover target must not be empty")
	}

	sess, err := m.ensureSession(ctx)
	if err != nil {
		return "", err
	}

	targetJSON, _ := json.Marshal(target)
	script := fmt.Sprintf(`(() => {
		const target = %s;
		const isVisible = (el) => {
			if (!el || el.nodeType !== 1) return false;
			const st = window.getComputedStyle(el);
			if (!st || st.display === 'none' || st.visibility === 'hidden' || parseFloat(st.opacity) === 0) return false;
			const rect = el.getBoundingClientRect();
			return rect.width > 0 || rect.height > 0 || el.offsetParent !== null;
		};
		const norm = (s) => String(s || '').replace(/\s+/g, ' ').trim();
		const lower = target.toLowerCase();

		let el = null;
		try { el = document.querySelector(target); } catch (_) { el = null; }
		if (!el) {
			const nodes = Array.from(document.querySelectorAll('button, a, [role="button"], [role="link"], [role="menuitem"], summary, label, li, div, span'))
				.filter(isVisible);
			const getLabel = (node) => norm(node.innerText || node.textContent || node.getAttribute('aria-label') || node.getAttribute('title') || '');
			el = nodes.find(n => getLabel(n).toLowerCase() === lower)
				|| nodes.find(n => getLabel(n).toLowerCase().includes(lower));
		}
		if (!el) {
			return { ok: false, error: 'element not found for hover: ' + target };
		}
		el.scrollIntoView({ block: 'center', inline: 'center', behavior: 'instant' });
		const rect = el.getBoundingClientRect();
		if (rect.width <= 0 && rect.height <= 0) {
			return { ok: false, error: 'element has zero dimensions for hover: ' + target };
		}
		const tag = el.tagName.toLowerCase();
		const idPart = el.id ? '#' + el.id : '';
		const label = norm(el.innerText || el.textContent || el.getAttribute('aria-label') || '').slice(0, 80);
		return {
			ok: true,
			x: rect.left + rect.width / 2,
			y: rect.top + rect.height / 2,
			description: label ? (tag + idPart + ' ("' + label + '")') : (tag + idPart)
		};
	})()`, string(targetJSON))

	val, err := m.Eval(ctx, script)
	if err != nil {
		return "", fmt.Errorf("hover eval failed: %w", err)
	}
	mp, ok := val.(map[string]any)
	if !ok {
		return "", errors.New("unexpected hover evaluation response")
	}
	if okFlag, _ := mp["ok"].(bool); !okFlag {
		errMsg, _ := mp["error"].(string)
		if errMsg == "" {
			errMsg = fmt.Sprintf("hover failed for %q", target)
		}
		return "", errors.New(errMsg)
	}

	x, _ := mp["x"].(float64)
	y, _ := mp["y"].(float64)
	if _, err := sess.call(ctx, "Input.dispatchMouseEvent", map[string]any{
		"type":   "mouseMoved",
		"x":      x,
		"y":      y,
		"button": "none",
	}); err != nil {
		return "", fmt.Errorf("hover mouseMoved failed: %w", err)
	}

	timer := time.NewTimer(80 * time.Millisecond)
	select {
	case <-timer.C:
	case <-ctx.Done():
		timer.Stop()
		return "", ctx.Err()
	}

	desc, _ := mp["description"].(string)
	return desc, nil
}

// SelectOption selects an <option> inside a <select> element matched by CSS selector, name,
// aria-label, id, or associated <label> text. Matches option by exact value first, then label/text.
func (m *Manager) SelectOption(ctx context.Context, selector, value string) (string, error) {
	target := strings.TrimSpace(selector)
	if target == "" {
		return "", errors.New("select_option target selector must not be empty")
	}

	targetJSON, _ := json.Marshal(target)
	valueJSON, _ := json.Marshal(value)
	script := fmt.Sprintf(`(() => {
		const target = %s;
		const wanted = %s;
		const norm = (s) => String(s || '').replace(/\s+/g, ' ').trim();
		const lowerTarget = target.toLowerCase();
		const lowerWanted = norm(wanted).toLowerCase();

		let el = null;
		try { el = document.querySelector(target); } catch (_) { el = null; }
		if (!el) {
			const selects = Array.from(document.querySelectorAll('select'));
			el = selects.find(n =>
				norm(n.getAttribute('aria-label')).toLowerCase() === lowerTarget ||
				norm(n.getAttribute('name')).toLowerCase() === lowerTarget ||
				norm(n.id).toLowerCase() === lowerTarget
			);
			if (!el) {
				for (const lbl of document.querySelectorAll('label')) {
					if (norm(lbl.textContent).toLowerCase().includes(lowerTarget)) {
						el = lbl.htmlFor ? document.getElementById(lbl.htmlFor) : lbl.querySelector('select');
						if (el) break;
					}
				}
			}
		}
		if (!el) {
			return { ok: false, error: 'select element not found: ' + target };
		}
		if (el.tagName !== 'SELECT') {
			return { ok: false, error: 'target element is not a <select>: ' + el.tagName.toLowerCase() };
		}
		if (el.disabled) {
			return { ok: false, error: 'select element is disabled: ' + target };
		}

		const options = Array.from(el.options || []);
		let match = options.find(o => o.value === wanted)
			|| options.find(o => norm(o.textContent || o.label) === norm(wanted))
			|| options.find(o => norm(o.textContent || o.label).toLowerCase() === lowerWanted);
		if (!match) {
			return { ok: false, error: 'option not found in select ' + target + ': ' + wanted };
		}
		if (match.disabled) {
			return { ok: false, error: 'option is disabled: ' + wanted };
		}

		el.scrollIntoView({ block: 'center', inline: 'center', behavior: 'instant' });
		if (typeof el.focus === 'function') el.focus();
		const desc = Object.getOwnPropertyDescriptor(window.HTMLSelectElement.prototype, 'value');
		if (desc && typeof desc.set === 'function') {
			desc.set.call(el, match.value);
		} else {
			el.value = match.value;
		}
		match.selected = true;
		el.dispatchEvent(new Event('input', { bubbles: true, cancelable: true }));
		el.dispatchEvent(new Event('change', { bubbles: true, cancelable: true }));
		return {
			ok: true,
			selectedValue: match.value,
			selectedText: norm(match.textContent || match.label || match.value)
		};
	})()`, string(targetJSON), string(valueJSON))

	val, err := m.Eval(ctx, script)
	if err != nil {
		return "", fmt.Errorf("select_option eval failed: %w", err)
	}
	mp, ok := val.(map[string]any)
	if !ok {
		return "", errors.New("unexpected select_option evaluation response")
	}
	if okFlag, _ := mp["ok"].(bool); !okFlag {
		errMsg, _ := mp["error"].(string)
		if errMsg == "" {
			errMsg = fmt.Sprintf("select_option failed for %q", target)
		}
		return "", errors.New(errMsg)
	}
	selText, _ := mp["selectedText"].(string)
	selVal, _ := mp["selectedValue"].(string)
	if selText != "" && selText != selVal {
		return fmt.Sprintf("%s (%s)", selText, selVal), nil
	}
	return selVal, nil
}

// Eval evaluates a JavaScript expression in the page context with returnByValue and awaitPromise enabled.
func (m *Manager) Eval(ctx context.Context, expression string) (any, error) {
	sess, err := m.ensureSession(ctx)
	if err != nil {
		return nil, err
	}

	resRaw, err := sess.call(ctx, "Runtime.evaluate", map[string]any{
		"expression":    expression,
		"returnByValue": true,
		"awaitPromise":  true,
	})
	if err != nil {
		return nil, fmt.Errorf("runtime evaluate failed: %w", err)
	}

	var evalResp struct {
		Result struct {
			Type        string          `json:"type"`
			Subtype     string          `json:"subtype"`
			Value       json.RawMessage `json:"value"`
			Description string          `json:"description"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text      string `json:"text"`
			Exception *struct {
				Description string `json:"description"`
				Value       any    `json:"value"`
			} `json:"exception"`
		} `json:"exceptionDetails"`
	}
	if err := json.Unmarshal(resRaw, &evalResp); err != nil {
		return nil, fmt.Errorf("unmarshal evaluate response: %w", err)
	}

	if evalResp.ExceptionDetails != nil {
		msg := evalResp.ExceptionDetails.Text
		if evalResp.ExceptionDetails.Exception != nil && evalResp.ExceptionDetails.Exception.Description != "" {
			msg = evalResp.ExceptionDetails.Exception.Description
		}
		return nil, fmt.Errorf("js exception: %s", msg)
	}

	if len(evalResp.Result.Value) == 0 || string(evalResp.Result.Value) == "undefined" {
		if evalResp.Result.Type == "undefined" {
			return nil, nil
		}
		if evalResp.Result.Description != "" {
			return evalResp.Result.Description, nil
		}
		return nil, nil
	}

	var decoded any
	if err := json.Unmarshal(evalResp.Result.Value, &decoded); err != nil {
		return string(evalResp.Result.Value), nil
	}
	return decoded, nil
}

// WaitFor polls until an element matching the CSS selector is present and visible, or until timeoutMs elapses.
func (m *Manager) WaitFor(ctx context.Context, selector string, timeoutMs int) error {
	sel := strings.TrimSpace(selector)
	if sel == "" {
		return errors.New("wait selector must not be empty")
	}
	if timeoutMs <= 0 {
		timeoutMs = 5000
	}

	selJSON, _ := json.Marshal(sel)
	expr := fmt.Sprintf(`(() => {
		try {
			const el = document.querySelector(%s);
			if (!el) return false;
			const st = window.getComputedStyle(el);
			if (!st || st.display === 'none' || st.visibility === 'hidden' || parseFloat(st.opacity) === 0) return false;
			return true;
		} catch (_) {
			return false;
		}
	})()`, string(selJSON))

	deadline := time.Now().Add(time.Duration(timeoutMs) * time.Millisecond)
	for {
		val, err := m.Eval(ctx, expr)
		if err != nil {
			return err
		}
		if found, _ := val.(bool); found {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timeout after %dms waiting for selector %q", timeoutMs, sel)
		}
		timer := time.NewTimer(100 * time.Millisecond)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		}
	}
}
