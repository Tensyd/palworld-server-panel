(() => {
    const control = "button:is(.primary, .secondary, .icon-button, .quick-command, .field-reset, .save-more-action), .save-more > summary";
    const groupSelector = "[data-glass-group], .save-slot-actions";
    const temporaryOptics = new WeakMap();
    let pointerPress = null;
    let keyboardPress = null;
    let openMenu = null;

    function glassBody(target) {
        const button = target instanceof Element ? target.closest(control) : null;
        if (!button || button.matches(":disabled") || button.closest(".hero-actions")) return null;
        return button.matches(".save-more-action") ? button : button.closest(groupSelector) || button;
    }

    function startPress(host) {
        host.dataset.glassInteractive = "";
        host.dataset.glassPressed = "";
        if (host.hasAttribute("data-glass-group") || document.documentElement.dataset.glassBackdrop !== "native") return;
        const pending = temporaryOptics.get(host);
        if (pending) {
            clearTimeout(pending.timer);
        } else {
            const dispose = window.PalworldLiquidGlass?.enhance(host, "control");
            if (dispose) temporaryOptics.set(host, { dispose, timer: null });
        }
    }

    function finishPress(press) {
        if (!press) return;
        const { host } = press;
        host.removeAttribute("data-glass-pressed");
        const pending = temporaryOptics.get(host);
        if (!pending) return;
        clearTimeout(pending.timer);
        pending.timer = setTimeout(() => {
            pending.dispose();
            temporaryOptics.delete(host);
        }, 240);
    }

    function highlightPointer(press, event) {
        const { host, bounds } = press;
        const x = Math.max(0, Math.min(100, (event.clientX - bounds.left) / bounds.width * 100));
        const y = Math.max(0, Math.min(100, (event.clientY - bounds.top) / bounds.height * 100));
        host.style.setProperty("--glass-press-x", x + "%");
        host.style.setProperty("--glass-press-y", y + "%");
    }

    function closeMenu(menu, restoreFocus = false) {
        if (!menu) return;
        menu.open = false;
        if (openMenu === menu) openMenu = null;
        if (restoreFocus) menu.querySelector("summary").focus({ preventScroll: true });
    }

    function positionMenu(menu) {
        const trigger = menu.querySelector("summary");
        const action = menu.querySelector(".save-more-action");
        const triggerBox = trigger.getBoundingClientRect();
        const height = action.offsetHeight + 12;
        const viewport = window.visualViewport;
        const bottomEdge = viewport ? viewport.offsetTop + viewport.height : window.innerHeight;
        const topEdge = viewport?.offsetTop || 0;
        const roomBelow = bottomEdge - triggerBox.bottom;
        const roomAbove = triggerBox.top - topEdge;
        menu.toggleAttribute("data-glass-menu-up", roomBelow < height && roomAbove > roomBelow);
    }

    function modalIsOpen() {
        return Boolean(document.querySelector(".modal-backdrop.is-open, .modal-card[open]"));
    }

    document.addEventListener("pointerdown", (event) => {
        if (openMenu && !openMenu.contains(event.target) && !modalIsOpen()) closeMenu(openMenu);
        if (event.button !== 0 || pointerPress) return;
        const host = glassBody(event.target);
        if (!host) return;
        pointerPress = { host, id: event.pointerId, bounds: host.getBoundingClientRect() };
        highlightPointer(pointerPress, event);
        startPress(host);
    }, { passive: true });

    document.addEventListener("pointermove", (event) => {
        if (pointerPress?.id === event.pointerId) highlightPointer(pointerPress, event);
    }, { passive: true });

    function releasePointer(event) {
        if (pointerPress?.id !== event.pointerId) return;
        finishPress(pointerPress);
        pointerPress = null;
    }

    document.addEventListener("pointerup", releasePointer, { passive: true });
    document.addEventListener("pointercancel", releasePointer, { passive: true });

    document.addEventListener("keydown", (event) => {
        if (event.defaultPrevented) return;
        if (openMenu && !openMenu.isConnected) openMenu = null;
        if (event.key === "Escape" && openMenu && !modalIsOpen()) {
            event.preventDefault();
            closeMenu(openMenu, true);
            return;
        }
        const menu = event.target.closest(".save-more > summary")?.parentElement;
        if (menu && (event.key === "ArrowDown" || event.key === "ArrowUp")) {
            const item = menu.querySelector(".save-more-action:enabled");
            event.preventDefault();
            menu.open = true;
            if (item) item.focus({ preventScroll: true });
            return;
        }
        if ((event.key !== " " && event.key !== "Enter") || event.repeat || keyboardPress) return;
        const host = glassBody(event.target);
        if (!host) return;
        host.style.removeProperty("--glass-press-x");
        host.style.removeProperty("--glass-press-y");
        keyboardPress = { host, key: event.key };
        startPress(host);
    });

    document.addEventListener("keyup", (event) => {
        if (event.key !== keyboardPress?.key) return;
        finishPress(keyboardPress);
        keyboardPress = null;
    });

    document.addEventListener("focusin", (event) => {
        if (openMenu && !openMenu.contains(event.target) && !modalIsOpen()) closeMenu(openMenu);
    });

    document.addEventListener("toggle", (event) => {
        const menu = event.target;
        if (!menu.matches(".save-more")) return;
        if (menu.open) {
            if (openMenu && openMenu !== menu) closeMenu(openMenu);
            openMenu = menu;
            positionMenu(menu);
        } else if (openMenu === menu) {
            openMenu = null;
        }
    }, true);

    window.addEventListener("blur", () => {
        finishPress(pointerPress);
        finishPress(keyboardPress);
        pointerPress = null;
        keyboardPress = null;
    });
    window.addEventListener("resize", () => {
        if (openMenu?.isConnected) positionMenu(openMenu);
    });

    function nextControl(event, buttons, current) {
        const index = buttons.indexOf(current);
        if (event.key === "Home") return buttons[0];
        if (event.key === "End") return buttons.at(-1);
        if (event.key === "ArrowRight") return buttons[(index + 1) % buttons.length];
        if (event.key === "ArrowLeft") return buttons[(index - 1 + buttons.length) % buttons.length];
        return null;
    }

    function setupToolbar(toolbar) {
        const buttons = Array.from(toolbar.querySelectorAll(":scope > button"));
        if (buttons.length < 2) return;
        toolbar.setAttribute("role", "toolbar");
        if (!toolbar.hasAttribute("aria-label")) {
            const title = toolbar.closest(".panel-header")?.querySelector("h2")?.textContent.trim();
            if (title) toolbar.setAttribute("aria-label", title + "操作");
        }
        toolbar.dataset.glassGroup = "";
        toolbar.dataset.liquidGlass = "control";
        let current = buttons[0];

        function syncTabStops() {
            const available = buttons.filter((button) => !button.disabled);
            const entry = available.includes(current) ? current : available[0];
            for (const button of buttons) button.tabIndex = button === entry ? 0 : -1;
        }

        toolbar.addEventListener("focusin", (event) => {
            if (!buttons.includes(event.target)) return;
            current = event.target;
            syncTabStops();
        });
        toolbar.addEventListener("keydown", (event) => {
            if (!buttons.includes(event.target)) return;
            const available = buttons.filter((button) => !button.disabled);
            const next = nextControl(event, available, event.target);
            if (!next) return;
            event.preventDefault();
            next.focus();
        });
        const visibility = new MutationObserver(syncTabStops);
        for (const button of buttons) visibility.observe(button, { attributes: true, attributeFilter: ["disabled"] });
        syncTabStops();
    }

    function setupFilters(group) {
        const buttons = Array.from(group.querySelectorAll(":scope > button"));
        const lens = document.createElement("span");
        lens.className = "glass-filter-lens";
        lens.dataset.liquidGlass = "lens";
        lens.setAttribute("aria-hidden", "true");
        group.prepend(lens);
        group.setAttribute("role", "group");
        let previous = null;
        let timer = null;

        function syncSelection() {
            const active = buttons.find((button) => button.classList.contains("is-active"));
            for (const button of buttons) button.setAttribute("aria-pressed", String(button === active));
            if (!active || !active.offsetWidth) return;
            if (previous && active !== previous && document.body.dataset.motion !== "off") {
                clearTimeout(timer);
                group.classList.add("is-filter-travelling");
                timer = setTimeout(() => group.classList.remove("is-filter-travelling"), 340);
            }
            previous = active;
            lens.style.setProperty("--filter-x", active.offsetLeft + "px");
            lens.style.setProperty("--filter-y", active.offsetTop + "px");
            lens.style.setProperty("--filter-w", active.offsetWidth + "px");
            lens.style.setProperty("--filter-h", active.offsetHeight + "px");
            group.dataset.glassFilterReady = "";
        }

        group.addEventListener("keydown", (event) => {
            if (!buttons.includes(event.target)) return;
            const next = nextControl(event, buttons, event.target);
            if (!next) return;
            event.preventDefault();
            next.focus();
            next.click();
        });
        const selection = new MutationObserver(syncSelection);
        const size = new ResizeObserver(syncSelection);
        for (const button of buttons) {
            selection.observe(button, { attributes: true, attributeFilter: ["class"] });
            size.observe(button);
        }
        size.observe(group);
        syncSelection();
    }

    document.querySelectorAll(".panel-header .button-row:not(.audit-toolbar), .quick-command-row").forEach(setupToolbar);
    document.querySelectorAll(".terminal-filters, .audit-filters, .chart-options").forEach(setupFilters);
})();
