/* Motion and feedback for confirmed operations across the panel. */

const setGlassConfirm = (() => {
    const track = document.querySelector("#glassConfirm");
    const thumb = document.querySelector("#glassConfirmThumb");
    const label = track.querySelector(".glass-confirm-label");
    const commit = document.querySelector("#dialogSubmit");
    let gesture;
    let position = 0;

    function move(value) {
        position = Math.max(0, Math.min(1, value));
        const travel = track.clientWidth - thumb.offsetWidth - 10;
        const offset = position * Math.max(0, travel);
        track.style.setProperty("--confirm-offset", offset + "px");
        track.style.setProperty("--confirm-fill", "calc(" + offset + "px + var(--confirm-thumb))");
        thumb.setAttribute("aria-valuenow", String(Math.round(position * 100)));
    }

    function finish(pointer, confirmed) {
        const active = gesture;
        gesture = undefined;
        track.classList.remove("is-dragging");
        if (thumb.hasPointerCapture(pointer)) thumb.releasePointerCapture(pointer);
        if (active && confirmed && position >= .92) commit.click();
        else move(0);
    }

    thumb.addEventListener("pointerdown", event => {
        if (!event.isPrimary || event.button !== 0 || gesture) return;
        const distance = track.clientWidth - thumb.offsetWidth - 10;
        if (distance <= 0) return;
        thumb.focus({ preventScroll: true });
        gesture = { pointer: event.pointerId, left: event.clientX - position * distance, distance };
        thumb.setPointerCapture(event.pointerId);
        track.classList.add("is-dragging");
    });

    thumb.addEventListener("pointermove", event => {
        if (gesture?.pointer === event.pointerId) move((event.clientX - gesture.left) / gesture.distance);
    });

    thumb.addEventListener("pointerup", event => {
        if (gesture?.pointer === event.pointerId) finish(event.pointerId, true);
    });
    thumb.addEventListener("pointercancel", event => {
        if (gesture?.pointer === event.pointerId) finish(event.pointerId, false);
    });
    thumb.addEventListener("lostpointercapture", event => {
        if (gesture?.pointer === event.pointerId) finish(event.pointerId, false);
    });

    thumb.addEventListener("keydown", event => {
        switch (event.key) {
            case "ArrowRight":
            case "ArrowUp":
                move(position + .1);
                break;
            case "ArrowLeft":
            case "ArrowDown":
                move(position - .1);
                break;
            case "Home":
                move(0);
                break;
            case "End":
                move(1);
                break;
            case "Enter":
            case " ":
                if (!event.repeat) commit.click();
                break;
            default:
                return;
        }
        event.preventDefault();
    });

    new ResizeObserver(() => move(position)).observe(track);

    return text => {
        gesture = undefined;
        track.classList.remove("is-dragging");
        track.hidden = !text;
        label.textContent = text ? "滑动" + text : "";
        thumb.setAttribute("aria-label", label.textContent);
        move(0);
    };
})();

const showToast = (() => {
    const tray = document.querySelector("#toastStack");
    const list = document.querySelector("#toastList");
    const announce = document.querySelector("#toastAnnouncement");
    const toggle = document.querySelector("#toastExpand");
    const clear = document.querySelector("#toastClear");
    const entries = [];
    let expanded = false;

    function schedule(entry) {
        clearTimeout(entry.timer);
        if (expanded || entry.node.matches(":hover, :focus-within")) return;
        entry.timer = setTimeout(() => remove(entry), 4600);
    }

    function render() {
        expanded &&= entries.length > 1;
        tray.classList.toggle("is-expanded", expanded);
        tray.classList.toggle("has-stack", !expanded && entries.length > 1);
        toggle.parentElement.hidden = entries.length <= 1;
        toggle.setAttribute("aria-expanded", String(expanded));
        toggle.textContent = expanded ? "收起通知" : "查看全部 " + entries.length + " 条通知";
        clear.hidden = !expanded;
        entries.forEach((entry, index) => {
            entry.node.hidden = !expanded && index > 0;
            if (!entry.node.hidden && !entry.releaseOptics && window.PalworldLiquidGlass) {
                entry.releaseOptics = window.PalworldLiquidGlass.enhance(entry.node, "toast");
            }
            schedule(entry);
        });
    }

    function remove(entry, immediate = false) {
        const index = entries.indexOf(entry);
        if (index < 0) return;
        clearTimeout(entry.timer);
        entries.splice(index, 1);
        if (immediate || entry.node.hidden || document.body.dataset.motion === "off") {
            entry.node.remove();
            entry.releaseOptics?.();
        } else {
            entry.node.classList.add("is-leaving");
            entry.node.inert = true;
            setTimeout(() => {
                entry.node.remove();
                entry.releaseOptics?.();
            }, 220);
        }
        render();
    }

    function allowSwipe(entry) {
        const toast = entry.node;
        let start;
        toast.addEventListener("pointerdown", event => {
            if (!event.isPrimary || event.button !== 0 || event.target.closest("button")) return;
            start = { pointer: event.pointerId, x: event.clientX };
            clearTimeout(entry.timer);
            toast.setPointerCapture(event.pointerId);
            toast.classList.add("is-swiping");
        });
        toast.addEventListener("pointermove", event => {
            if (start?.pointer !== event.pointerId) return;
            toast.style.setProperty("--toast-drag", (event.clientX - start.x) + "px");
        });
        function release(event) {
            if (!start || start.pointer !== event.pointerId) return;
            const distance = event.clientX - start.x;
            const dismissed = event.type === "pointerup" && Math.abs(distance) > 64;
            start = undefined;
            toast.classList.remove("is-swiping");
            if (dismissed) {
                toast.style.setProperty("--toast-drag", (Math.sign(distance) * 100) + "%");
                remove(entry);
            } else {
                toast.style.removeProperty("--toast-drag");
                schedule(entry);
            }
        }
        toast.addEventListener("pointerup", release);
        toast.addEventListener("pointercancel", release);
        toast.addEventListener("lostpointercapture", release);
    }

    toggle.addEventListener("click", () => {
        expanded = !expanded;
        render();
    });
    clear.addEventListener("click", () => {
        [...entries].forEach(entry => remove(entry, true));
        document.querySelector(".tab-button.is-active")?.focus({ preventScroll: true });
    });

    return (message, type = "info") => {
        if (!message) return;
        if (entries.length === 5) remove(entries.at(-1), true);
        const node = document.createElement("div");
        node.className = "toast " + type;
        const text = document.createElement("span");
        text.textContent = message;
        const dismiss = document.createElement("button");
        dismiss.type = "button";
        dismiss.className = "toast-dismiss";
        dismiss.setAttribute("aria-label", "关闭这条通知");
        dismiss.textContent = "×";
        node.append(text, dismiss);

        const entry = { node };
        dismiss.addEventListener("click", () => {
            remove(entry);
            const visibleClose = entries[0]?.node.querySelector(".toast-dismiss");
            (visibleClose || document.querySelector(".tab-button.is-active"))?.focus({ preventScroll: true });
        });
        node.addEventListener("click", event => {
            if (!event.target.closest("button") && entries.includes(entry) && entries.length > 1 && !expanded) {
                expanded = true;
                render();
            }
        });
        node.addEventListener("pointerenter", () => clearTimeout(entry.timer));
        node.addEventListener("pointerleave", () => schedule(entry));
        node.addEventListener("focusin", () => clearTimeout(entry.timer));
        node.addEventListener("focusout", () => queueMicrotask(() => schedule(entry)));
        allowSwipe(entry);
        entries.unshift(entry);
        list.prepend(node);
        announce.textContent = message;
        render();
    };
})();

const beginGlassAction = (() => {
    const timers = new WeakMap();

    return target => {
        const button = typeof target === "string" ? document.querySelector(target) : target;
        if (!button) return undefined;
        clearTimeout(timers.get(button)?.timer);
        const action = {};
        timers.set(button, action);
        button.dataset.glassAction = "";
        button.dataset.glassPhase = "pending";
        button.setAttribute("aria-busy", "true");

        return success => {
            if (timers.get(button) !== action) return;
            button.removeAttribute("aria-busy");
            button.dataset.glassPhase = success ? "success" : "error";
            action.timer = setTimeout(() => {
                delete button.dataset.glassPhase;
                timers.delete(button);
            }, 1250);
        };
    };
})();
