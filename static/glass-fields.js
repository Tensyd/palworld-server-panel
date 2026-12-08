(() => {
    const entrySelector = 'input:not([type]), input:is([type="text"], [type="search"], [type="password"], [type="number"]), textarea';
    const selectSelector = 'select:not([multiple], [size])';
    const rangeSelector = 'input[type="range"]';
    const switchSelector = ".glass-switch-track";
    const selector = [entrySelector, selectSelector, rangeSelector, switchSelector].join(", ");
    const fields = new WeakMap();
    const ranges = new WeakMap();
    const switches = new WeakMap();
    const motion = window.matchMedia("(prefers-reduced-motion: reduce)");
    let errorSequence = 0;
    let pendingInvalid = null;
    let activeRange = null;

    function attachOptics(target) {
        return window.PalworldLiquidGlass?.enhance(target, "field");
    }

    function labelOf(control) {
        const label = control.labels?.[0];
        return control.getAttribute("aria-label")
            || label?.querySelector("span:first-child")?.textContent.trim()
            || label?.textContent.trim()
            || "输入内容";
    }

    function refocus(control) {
        control.focus({ preventScroll: true });
    }

    function mountEntry(control) {
        if (fields.has(control) || !control.parentElement) return;

        const wrapper = document.createElement("span");
        wrapper.className = "glass-entry";
        control.before(wrapper);
        wrapper.append(control);
        const record = { wrapper };
        fields.set(control, record);

        if (control.type === "search") {
            wrapper.classList.add("is-search");
            const icon = document.createElement("span");
            icon.className = "glass-search-icon";
            icon.setAttribute("aria-hidden", "true");
            wrapper.append(icon);
        }

        // An implicitly labelled field must not contain a second control.
        if (control.type !== "number" && !wrapper.closest("label")) {
            if (!control.placeholder) control.placeholder = " ";
            const drop = document.createElement("button");
            drop.type = "button";
            drop.className = "glass-clear";
            drop.setAttribute("aria-label", "清空" + labelOf(control));
            drop.addEventListener("pointerdown", (event) => {
                if (event.pointerType === "mouse") event.preventDefault();
            });
            drop.addEventListener("click", () => {
                if (control.matches(":disabled, [readonly]") || !control.value) return;
                control.value = "";
                control.dispatchEvent(new Event("input", { bubbles: true }));
                refocus(control);
            });
            wrapper.append(drop);
        }
    }

    function syncRange(control) {
        const range = ranges.get(control);
        if (!range) return;
        const min = control.min === "" ? 0 : Number(control.min);
        const max = control.max === "" ? 100 : Number(control.max);
        const ratio = max > min ? (control.valueAsNumber - min) / (max - min) : 0;
        const progress = Math.min(1, Math.max(0, ratio || 0));
        range.wrapper.style.setProperty("--range-position", (progress * 100) + "%");
        range.wrapper.style.setProperty("--range-end-adjustment", ((.5 - progress) * 25) + "px");
    }

    function mountRange(control) {
        if (ranges.has(control) || !control.parentElement) return;

        const field = control.closest(".field");
        const textControl = field?.querySelector("[data-key]");
        if (textControl && !control.hasAttribute("aria-label")) {
            control.setAttribute("aria-label", labelOf(textControl) + "滑块");
        }

        const wrapper = document.createElement("span");
        wrapper.className = "glass-range";
        const lens = document.createElement("span");
        lens.className = "glass-range-lens";
        lens.setAttribute("aria-hidden", "true");
        control.before(wrapper);
        wrapper.append(control, lens);
        ranges.set(control, { wrapper, lens });
        syncRange(control);
    }

    function mountSwitch(track) {
        if (switches.has(track)) return;
        const knob = document.createElement("span");
        knob.className = "glass-switch-knob";
        track.append(knob);
        track.classList.add("has-glass-knob");
        switches.set(track, { knob });
    }

    function mount(control) {
        if (control.matches(entrySelector)) {
            mountEntry(control);
        } else if (control.matches(rangeSelector)) {
            mountRange(control);
        } else if (control.matches(switchSelector)) {
            mountSwitch(control);
        } else if (control.matches(selectSelector)) {
            control.classList.add("glass-native-select");
        }
    }

    function clearError(control) {
        const record = fields.get(control);
        if (!record?.message) return;
        record.wrapper.removeAttribute("data-field-invalid");
        if (record.invalidBefore === null) control.removeAttribute("aria-invalid");
        else control.setAttribute("aria-invalid", record.invalidBefore);
        const ids = (control.getAttribute("aria-describedby") || "").split(/\s+/);
        const other = ids.filter((id) => id && id !== record.message.id);
        if (other.length) control.setAttribute("aria-describedby", other.join(" "));
        else control.removeAttribute("aria-describedby");
        record.message.remove();
        record.message = null;
    }

    function showError(control, message, { focus = false } = {}) {
        if (!control?.matches(entrySelector) || !message) return;
        mountEntry(control);
        const record = fields.get(control);
        if (!record) return;

        if (!record.message) {
            const hint = document.createElement("span");
            hint.className = "glass-field-error";
            hint.id = "glass-field-error-" + (++errorSequence);
            hint.setAttribute("aria-live", "polite");
            record.invalidBefore = control.getAttribute("aria-invalid");
            control.setAttribute("aria-invalid", "true");
            control.setAttribute("aria-describedby", [control.getAttribute("aria-describedby"), hint.id].filter(Boolean).join(" "));
            record.wrapper.after(hint);
            record.message = hint;
        }
        record.message.textContent = message;
        record.wrapper.dataset.fieldInvalid = "";
        if (focus) {
            const collapsed = control.closest("details:not([open])");
            if (collapsed) collapsed.open = true;
            control.focus();
        }
        if (!motion.matches && document.body.dataset.motion !== "off") {
            record.shake?.cancel();
            record.shake = record.wrapper.animate?.(
                [0, -3, 3, -2, 2, 0].map((distance) => ({ transform: "translateX(" + distance + "px)" })),
                { duration: 200, easing: "ease-in-out" }
            );
        }
    }

    function groupLogSearch() {
        const search = document.querySelector("#logSearchInput");
        const entry = fields.get(search)?.wrapper;
        const toolbar = entry?.closest(".terminal-toolbar");
        const layers = toolbar?.querySelector(".terminal-filters");
        if (!entry || !layers) return;

        const surface = document.createElement("div");
        surface.className = "glass-log-search";
        entry.before(surface);
        surface.append(entry, layers);
        toolbar.classList.add("has-glass-search");
    }

    function watchRoot(root) {
        if (!root) return;
        new MutationObserver((changes) => {
            for (const { addedNodes } of changes) {
                for (const node of addedNodes) {
                    if (!(node instanceof Element)) continue;
                    if (node.matches(selector)) mount(node);
                    node.querySelectorAll(selector).forEach(mount);
                }
            }
        }).observe(root, { subtree: true, childList: true });
    }

    document.querySelectorAll(selector).forEach(mount);
    groupLogSearch();
    watchRoot(document.querySelector("#configSections"));
    watchRoot(document.querySelector("#dialogBody"));

    let activeEntry = null;
    document.addEventListener("focusin", (event) => {
        const target = event.target.closest(".glass-entry, .glass-native-select");
        if (activeEntry?.target === target) return;
        activeEntry?.dispose?.();
        if (!target) {
            activeEntry = null;
            return;
        }
        const surface = target.querySelector("input, textarea") || target;
        const clearDrop = target.querySelector(".glass-clear");
        const disposeSurface = attachOptics(surface);
        const disposeDrop = clearDrop ? attachOptics(clearDrop) : null;
        activeEntry = {
            target,
            dispose() {
                disposeSurface?.();
                disposeDrop?.();
            },
        };
    });
    document.addEventListener("focusout", () => {
        queueMicrotask(() => {
            if (activeEntry && !activeEntry.target.contains(document.activeElement)) {
                activeEntry.dispose?.();
                activeEntry = null;
            }
        });
    });
    document.addEventListener("invalid", (event) => {
        const control = event.target;
        if (!control.matches(entrySelector) || !control.validationMessage) return;
        event.preventDefault();
        showError(control, control.validationMessage);
        if (pendingInvalid) return;
        pendingInvalid = control;
        queueMicrotask(() => {
            pendingInvalid?.focus();
            pendingInvalid = null;
        });
    }, true);

    document.addEventListener("input", (event) => {
        const control = event.target;
        if (ranges.has(control)) syncRange(control);
        else clearError(control);
    });

    document.addEventListener("pointerdown", (event) => {
        const control = event.target;
        const range = ranges.get(control);
        if (!range || activeRange || control.matches(":disabled") || event.button !== 0) return;
        range.wrapper.classList.add("is-sliding");
        activeRange = { ...range, control, pointer: event.pointerId, dispose: attachOptics(range.lens) };
        requestAnimationFrame(() => syncRange(control));
    });

    function releaseRange(event) {
        if (!activeRange || (event?.pointerId !== undefined && event.pointerId !== activeRange.pointer)) return;
        activeRange.wrapper.classList.remove("is-sliding");
        activeRange.dispose?.();
        syncRange(activeRange.control);
        activeRange = null;
    }

    document.addEventListener("pointerup", releaseRange);
    document.addEventListener("pointercancel", releaseRange);
    document.addEventListener("lostpointercapture", releaseRange);
    window.addEventListener("blur", () => releaseRange());

    function springSwitch(track) {
        const entry = switches.get(track);
        if (!entry || motion.matches || document.body.dataset.motion === "off") return;
        clearTimeout(entry.timer);
        entry.dispose?.();
        track.classList.remove("is-switching");
        void entry.knob.offsetWidth;
        track.classList.add("is-switching");
        entry.dispose = attachOptics(entry.knob);
        entry.timer = setTimeout(() => {
            track.classList.remove("is-switching");
            entry.dispose?.();
            entry.dispose = null;
        }, 280);
    }

    document.addEventListener("change", (event) => {
        if (event.target.matches(".glass-switch")) springSwitch(event.target.nextElementSibling);
    });
    document.addEventListener("click", (event) => {
        springSwitch(event.target.closest?.(".glass-toggle")?.querySelector(switchSelector));
    });

    window.PalworldGlassFields = { showError, clearError, syncRange };
})();
