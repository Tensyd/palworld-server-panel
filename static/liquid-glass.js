(() => {
    const profiles = {
        dock: { strength: 13, rimWidth: 13, curve: 1.65, magnification: .075 },
        lens: { strength: 9, rimWidth: 11, curve: 1.75, magnification: .12 },
        field: { strength: 5, rimWidth: 5, curve: 1.65, magnification: .09 },
        control: { strength: 7, rimWidth: 9, curve: 1.75, magnification: .08 },
        toast: { strength: 11, rimWidth: 14, curve: 2, magnification: .035 },
        dialog: { strength: 19, rimWidth: 22, curve: 2.2, magnification: .026 },
    };
    const namespace = "http://www.w3.org/2000/svg";
    const canvas = document.createElement("canvas");
    const context = canvas.getContext("2d");
    const targets = document.querySelectorAll("[data-liquid-glass]");
    if (!context || !targets.length || !CSS.supports("filter", 'url("#glass")')) return;

    // Parsing a URL here does not guarantee that the compositor can run the SVG
    // filter. The dock instead distorts a real, aligned copy of its hero scene.
    const nativeBackdrop = /\b(?:HeadlessChrome|Chrome|Chromium)\/\d+/.test(navigator.userAgent)
        && !/\b(?:iPhone|iPad|iPod)\b/.test(navigator.userAgent)
        && CSS.supports("backdrop-filter", 'url("#glass")');
    if (nativeBackdrop) document.documentElement.dataset.glassBackdrop = "native";

    function svgElement(name, attributes) {
        const element = document.createElementNS(namespace, name);
        for (const [key, value] of Object.entries(attributes)) element.setAttribute(key, value);
        return element;
    }

    const host = svgElement("svg", { width: 0, height: 0, "aria-hidden": "true", focusable: "false" });
    host.style.position = "absolute";
    host.style.pointerEvents = "none";
    const defs = svgElement("defs", {});
    host.append(defs);
    document.body.append(host);

    function makeFilter(target, name, index) {
        const filter = svgElement("filter", {
            id: "palworld-refraction-" + index,
            filterUnits: "userSpaceOnUse",
            primitiveUnits: "userSpaceOnUse",
            "color-interpolation-filters": "sRGB",
            x: 0,
            y: 0,
        });
        const image = svgElement("feImage", {
            x: 0,
            y: 0,
            preserveAspectRatio: "none",
            result: "signedMap",
        });
        const warp = svgElement("feDisplacementMap", {
            in: "SourceGraphic",
            in2: "signedMap",
            xChannelSelector: "R",
            yChannelSelector: "G",
        });
        filter.append(image, warp);
        defs.append(filter);
        return { target, name, filter, image, warp, width: 0, height: 0, timer: null };
    }

    function paintMap(width, height, radius, profile) {
        const density = Math.min(1, 352 / Math.max(width, height));
        canvas.width = Math.max(1, Math.round(width * density));
        canvas.height = Math.max(1, Math.round(height * density));
        const image = context.createImageData(canvas.width, canvas.height);
        const halfWidth = width / 2;
        const halfHeight = height / 2;
        const shortHalf = Math.min(halfWidth, halfHeight);
        const band = Math.min(profile.rimWidth, shortHalf);
        const strength = Math.min(profile.strength, shortHalf * .66);
        const scale = 2 * (strength + Math.max(halfWidth, halfHeight) * profile.magnification);

        // SVG adds scale*(channel-.5) to the source position. Red and green
        // encode pixel offsets. The rounded box distance defines the thin curved
        // bevel; the interior samples closer to the center to enlarge the scene.
        for (let row = 0; row < canvas.height; row++) {
            const y = (row + .5) / canvas.height * height - halfHeight;
            const edgeY = Math.abs(y) - halfHeight + radius;
            const positiveY = Math.max(edgeY, 0);
            for (let column = 0; column < canvas.width; column++) {
                const x = (column + .5) / canvas.width * width - halfWidth;
                const edgeX = Math.abs(x) - halfWidth + radius;
                const positiveX = Math.max(edgeX, 0);
                const outer = Math.sqrt(positiveX * positiveX + positiveY * positiveY);
                const distance = outer + Math.min(Math.max(edgeX, edgeY), 0) - radius;
                let shiftX = 0;
                let shiftY = 0;
                if (distance <= 0) {
                    const depth = Math.min(1, -distance / band);
                    const inner = depth * depth * (3 - 2 * depth);
                    const magnification = 1 - 1 / (1 + profile.magnification * inner);
                    shiftX = -x * magnification;
                    shiftY = -y * magnification;
                    const bend = strength * (1 - depth) ** profile.curve;
                    if (outer) {
                        shiftX -= Math.sign(x) * positiveX / outer * bend;
                        shiftY -= Math.sign(y) * positiveY / outer * bend;
                    } else if (edgeX > edgeY) {
                        shiftX -= Math.sign(x) * bend;
                    } else {
                        shiftY -= Math.sign(y) * bend;
                    }
                }
                const pixel = (row * canvas.width + column) * 4;
                image.data[pixel] = 255 * (.5 + shiftX / scale);
                image.data[pixel + 1] = 255 * (.5 + shiftY / scale);
                image.data[pixel + 2] = 128;
                image.data[pixel + 3] = 255;
            }
        }

        context.putImageData(image, 0, 0);
        return { url: canvas.toDataURL("image/png"), scale };
    }

    function buildMap(entry) {
        const { target, name, filter, image, warp, width, height } = entry;
        entry.timer = null;
        if (!width || !height) return;
        const shortHalf = Math.min(width, height) / 2;
        const radiusValue = getComputedStyle(target).borderTopLeftRadius.split(" ")[0];
        const radiusNumber = Number.parseFloat(radiusValue);
        const radius = Math.min(shortHalf, (radiusValue.endsWith("%")
            ? Math.min(width, height) * radiusNumber / 100
            : radiusNumber) || 0);
        const map = paintMap(width, height, radius, profiles[name]);
        image.setAttribute("href", map.url);
        warp.setAttribute("scale", map.scale);
        if (!target.hasAttribute("data-glass-ready")) {
            target.style.setProperty("--liquid-refraction", 'url("#' + filter.id + '")');
            target.dataset.glassReady = "";
        }
    }

    function measure(entry) {
        const { target, filter, image, name } = entry;
        const width = target.offsetWidth;
        const height = target.offsetHeight;
        if (!width || !height || (width === entry.width && height === entry.height)) return;
        entry.width = width;
        entry.height = height;
        for (const element of [filter, image]) {
            element.setAttribute("width", width);
            element.setAttribute("height", height);
        }

        // The lens width animates between tabs. Stretch the last displacement
        // image with it, then generate its exact geometry when it has settled.
        if (name === "lens" && target.hasAttribute("data-glass-ready")) {
            clearTimeout(entry.timer);
            entry.timer = setTimeout(() => buildMap(entry), 90);
        } else {
            buildMap(entry);
        }
    }

    // Paint the same screen coordinates under the small lens, never a DOM
    // snapshot. Scrolling only updates the origin, not the displacement map.
    const wallpaper = document.querySelector(".wallpaper");
    let pendingAlign = false;
    function alignScene(dock) {
        if (pendingAlign || !wallpaper) return;
        pendingAlign = true;
        requestAnimationFrame(() => {
            pendingAlign = false;
            if (!dock.clientWidth) return;
            const scene = wallpaper.getBoundingClientRect();
            const lens = dock.getBoundingClientRect();
            const style = dock.style;
            style.setProperty("--glass-scene-width", scene.width + "px");
            style.setProperty("--glass-scene-height", scene.height + "px");
            style.setProperty("--glass-scene-left", (scene.left - lens.left) + "px");
            style.setProperty("--glass-scene-top", (scene.top - lens.top) + "px");
        });
    }

    function observeScene(target) {
        const sync = () => alignScene(target);
        const position = new ResizeObserver(sync);
        position.observe(wallpaper);
        position.observe(target);
        position.observe(target.closest(".hero-panel"));
        window.addEventListener("scroll", sync, { passive: true });
        sync();
        return () => {
            position.disconnect();
            window.removeEventListener("scroll", sync);
        };
    }

    let filterSequence = 0;
    const entries = new WeakMap();
    const sizes = new ResizeObserver((changes) => {
        for (const { target } of changes) {
            const entry = entries.get(target);
            if (entry) measure(entry);
        }
    });

    function enhance(target, name) {
        if (!(target instanceof HTMLElement) || !Object.hasOwn(profiles, name)) return;
        if (name !== "dock" && !nativeBackdrop) return;
        if (entries.has(target)) return entries.get(target).dispose;

        const entry = makeFilter(target, name, filterSequence++);
        entries.set(target, entry);
        const disconnect = name === "dock" && wallpaper ? observeScene(target) : null;
        sizes.observe(target);
        measure(entry);
        entry.dispose = () => {
            if (entries.get(target) !== entry) return;
            clearTimeout(entry.timer);
            disconnect?.();
            sizes.unobserve(target);
            entries.delete(target);
            entry.filter.remove();
            delete target.dataset.glassReady;
            target.style.removeProperty("--liquid-refraction");
        };
        return entry.dispose;
    }

    // Follow the light on pointer-capable devices. Background updates are
    // restricted to the hovered surface and batched with the next paint.
    const pointer = matchMedia("(hover: hover) and (pointer: fine)");
    let highlighted;
    let frame;
    function clearLight() {
        cancelAnimationFrame(frame);
        highlighted?.removeAttribute("data-shine");
        highlighted = null;
    }
    document.addEventListener("pointermove", event => {
        const host = pointer.matches && document.body.dataset.motion === "luxe" && !document.body.hasAttribute("data-opaque")
            ? event.target.closest?.(".tool, .metric, .hero-actions") : null;
        if (host !== highlighted) clearLight();
        if (!host) return;
        highlighted = host;
        cancelAnimationFrame(frame);
        frame = requestAnimationFrame(() => {
            const { left, top, width, height } = host.getBoundingClientRect();
            host.style.setProperty("--shine-x", (event.clientX - left) / width * 100 + "%");
            host.style.setProperty("--shine-y", (event.clientY - top) / height * 100 + "%");
            host.dataset.shine = "";
        });
    }, { passive: true });
    document.documentElement.addEventListener("pointerleave", clearLight);
    window.addEventListener("blur", clearLight);

    window.PalworldLiquidGlass = Object.freeze({ enhance });
    targets.forEach(target => enhance(target, target.dataset.liquidGlass));
    document.dispatchEvent(new Event("palworld:glass-ready"));
})();
