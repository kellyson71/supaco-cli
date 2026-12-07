// ==UserScript==
// @name         Supaco · entrega no Classroom
// @namespace    https://github.com/kellyson71/supaco-cli
// @version      1.4.3
// @description  Anexa o PDF e o link da atividade resolvida pelo supaco; entrega sozinho só quando o pedido manda
// @match        https://classroom.google.com/*
// @match        https://*.google.com/picker*
// @run-at       document-start
// @grant        GM_getValue
// @grant        GM_setValue
// @grant        GM_xmlhttpRequest
// @connect      127.0.0.1
// ==/UserScript==

// `supaco entregar` abre a atividade com "#supaco=<dados>" no endereço. Este script lê os dados,
// anexa os arquivos (Adicionar ou criar → Arquivo) e os links (→ Link) e para: o Entregar fica
// para a pessoa. O seletor de arquivos do Google é outra página, dentro de um quadro: lá roda a
// segunda metade deste mesmo script, que recebe o arquivo e o entrega ao campo de upload.
(() => {
    "use strict";
    const KEY = "supaco-entrega";
    const UPLOAD = "supaco-upload"; // pedido de upload, compartilhado entre a página e o seletor
    const DONE = "supaco-upload-done";

    // Fora do Tampermonkey (testes numa página simulada) os valores vão para o localStorage
    const store = {
        get: key => {
            if (typeof GM_getValue === "function") return GM_getValue(key, null);
            try { return JSON.parse(localStorage.getItem(key)); } catch (e) { return null; }
        },
        set: (key, value) => {
            if (typeof GM_setValue === "function") GM_setValue(key, value);
            else localStorage.setItem(key, JSON.stringify(value));
        },
    };

    // Busca o arquivo que o supaco está servindo em 127.0.0.1. Uma página https não pode pedir
    // http direto; o Tampermonkey pode, por fora da página.
    function download(url) {
        if (typeof GM_xmlhttpRequest !== "function") return fetch(url).then(r => r.blob());
        return new Promise((resolve, reject) => GM_xmlhttpRequest({
            method: "GET", url, responseType: "blob",
            onload: r => r.status === 200 ? resolve(r.response) : reject(new Error(`HTTP ${r.status}`)),
            onerror: () => reject(new Error("o supaco não está mais servindo o arquivo")),
        }));
    }

    // Registro do que o script encontra: vai para o console e para o supaco (só na própria
    // máquina), que grava em logs/entrega.log. É como quem conserta o script enxerga a página.
    let logURL = "";
    function log(step, detail) {
        const line = { at: new Date().toISOString(), where: /\/picker/.test(location.pathname) ? "seletor" : "página", step, detail };
        console.info("[supaco]", step, detail === undefined ? "" : detail);
        if (!logURL || typeof GM_xmlhttpRequest !== "function") return;
        try {
            GM_xmlhttpRequest({ method: "POST", url: logURL, data: JSON.stringify(line), headers: { "Content-Type": "application/json" } });
        } catch (e) { /* o registro nunca pode atrapalhar a entrega */ }
    }
    const snip = (el, n = 500) => el ? el.outerHTML.replace(/\s+/g, " ").slice(0, n) : "(não achei)";

    const sleep = ms => new Promise(resolve => setTimeout(resolve, ms));
    const visible = el => el.getClientRects().length > 0;
    const enabled = el => !el.disabled && el.getAttribute("aria-disabled") !== "true";

    async function waitFor(probe, ms = 15000) {
        const end = Date.now() + ms;
        while (Date.now() < end) {
            const found = probe();
            if (found) return found;
            await sleep(250);
        }
        return null;
    }

    // ── Dentro do seletor de arquivos ────────────────────────────────────────────
    // O seletor do Drive muda de tempos em tempos: tenta cada forma de entregar o arquivo e só
    // considera feito quando o upload aparece (nome do arquivo ou barra de progresso).
    async function pickerSide() {
        const job = store.get(UPLOAD);
        if (!job || !Array.isArray(job.files) || job.until < Date.now()) return;
        logURL = job.log || "";
        log("seletor aberto", location.origin + location.pathname);
        store.set(UPLOAD, null); // um pedido, um envio

        const fail = error => {
            log("falha ao entregar o arquivo", error);
            store.set(DONE, { at: Date.now(), ok: false, error });
        };
        let files;
        try {
            files = [];
            for (const file of job.files) {
                const blob = await download(file.url);
                // copia os bytes para este contexto: um Blob vindo do Tampermonkey pode ser
                // ilegível para o seletor, que aí começa o upload e desiste na hora
                const bytes = new Uint8Array(await blob.arrayBuffer());
                const type = file.name.toLowerCase().endsWith(".pdf") ? "application/pdf" : (blob.type || "application/octet-stream");
                files.push(new File([bytes], file.name, { type, lastModified: Date.now() }));
            }
        } catch (e) {
            return fail(String(e.message || e));
        }
        const names = files.map(f => f.name);
        log("arquivos baixados do supaco", files.map(f => ({ nome: f.name, bytes: f.size, tipo: f.type })));
        if (files.some(f => f.size < 1024)) return fail("o arquivo chegou vazio do supaco (" + files.map(f => f.size).join(", ") + " bytes)");
        // o que o seletor mostra logo depois: é assim que se vê por que um upload "pisca" e some
        const watchAfter = async how => {
            let waited = 0;
            for (const ms of [500, 1500, 3000, 6000, 10000]) {
                await sleep(ms - waited);
                waited = ms;
                const text = (document.body.innerText || "").replace(/\s+/g, " ").trim();
                log(`seletor ${ms / 1000}s depois (${how})`, {
                    texto: text.slice(0, 400),
                    progresso: !!document.querySelector('[role="progressbar"]'),
                    alertas: [...document.querySelectorAll('[role="alert"], [aria-live]')].map(a => (a.innerText || "").trim()).filter(Boolean).slice(0, 4),
                    campos: document.querySelectorAll('input[type="file"]').length,
                });
            }
        };
        const transfer = () => {
            const dt = new DataTransfer();
            files.forEach(f => dt.items.add(f));
            return dt;
        };
        const stem = n => n.replace(/\.[^.]+$/, "").slice(0, 40);
        // o seletor tem uma barra de progresso escondida desde que abre: ela não prova nada.
        // Vale o nome do arquivo na tela, ou o texto do upload em andamento.
        let baseline = "";
        const uploading = () => {
            const text = (document.body.innerText || "").replace(/\s+/g, " ");
            if (text === baseline) return false;
            return names.some(n => text.includes(stem(n))) || /fazendo upload|enviando \d|uploading|upload conclu|upload complete|\d+%/i.test(text);
        };

        // 1. a aba de upload (os campos de arquivo só existem nela)
        const tab = await waitFor(() => find([/^Fazer upload$/i, /^Upload$/i]), 15000);
        if (tab && tab.getAttribute("aria-selected") !== "true") {
            await activate(tab, () => document.querySelector('input[type="file"]'), "aba Fazer upload");
        }
        await waitFor(() => document.querySelector('input[type="file"]') || find([/^Procurar$/i, /^Browse$/i]), 15000);

        await sleep(400);
        baseline = (document.body.innerText || "").replace(/\s+/g, " ");

        // 2. todos os campos de arquivo (o primeiro pode ser um de pasta, ou um que ninguém escuta)
        const inputs = [...document.querySelectorAll('input[type="file"]')];
        log("campos de arquivo no seletor", inputs.map(i => `${i.multiple ? "múltiplo" : "simples"} ${i.webkitdirectory ? "pasta" : "arquivo"} accept=${i.accept || "*"}`));
        for (const input of inputs.filter(i => !i.webkitdirectory)) {
            input.files = transfer().files;
            input.dispatchEvent(new Event("input", { bubbles: true }));
            input.dispatchEvent(new Event("change", { bubbles: true }));
            if (await waitFor(uploading, 5000)) {
                log("arquivo entregue ao seletor", { como: "campo de arquivo", arquivos: names });
                store.set(DONE, { at: Date.now(), ok: true });
                return watchAfter("campo de arquivo");
            }
        }

        // 3. arrastar e soltar na área do upload
        const hint = find([/arraste/i, /drag/i]) || find([/^Procurar$/i, /^Browse$/i]);
        let zone = hint;
        for (let el = hint; el && el !== document.body; el = el.parentElement) {
            const box = el.getBoundingClientRect();
            if (box.width > 400 && box.height > 200) { zone = el; break; }
        }
        const targets = [zone, hint, document.body].filter((el, i, all) => el && all.indexOf(el) === i);
        for (const target of targets) {
            log("tentando arrastar e soltar", snip(target, 160));
            const box = target.getBoundingClientRect();
            const at = { bubbles: true, cancelable: true, composed: true, clientX: box.left + box.width / 2, clientY: box.top + box.height / 2 };
            for (const type of ["dragenter", "dragover", "drop"]) {
                target.dispatchEvent(new DragEvent(type, { ...at, dataTransfer: transfer() }));
                await sleep(type === "drop" ? 0 : 120);
            }
            if (await waitFor(uploading, 6000)) {
                log("arquivo entregue ao seletor", { como: "arrastar e soltar", alvo: snip(target, 200), arquivos: names });
                store.set(DONE, { at: Date.now(), ok: true });
                return watchAfter("arrastar e soltar");
            }
        }
        diagnose("seletor do Drive", zone, ...inputs);
        log("o seletor não aceitou o arquivo", snip(document.body, 1500));
        fail("o seletor do Drive não aceitou o arquivo");
    }


    // ── Na página da atividade ───────────────────────────────────────────────────

    // O Classroom troca de página sem recarregar e às vezes reescreve o endereço (/u/1/...):
    // o pedido fica na sessão da aba até ser cumprido.
    function takeJob() {
        const match = location.hash.match(/supaco=([A-Za-z0-9_-]+)/);
        if (match) {
            try {
                const bytes = Uint8Array.from(atob(match[1].replace(/-/g, "+").replace(/_/g, "/")), c => c.charCodeAt(0));
                sessionStorage.setItem(KEY, new TextDecoder().decode(bytes));
            } catch (e) {
                console.warn("[supaco] pedido ilegível", e);
            }
            history.replaceState(null, "", location.pathname + location.search);
        }
        try {
            return JSON.parse(sessionStorage.getItem(KEY));
        } catch (e) {
            return null;
        }
    }

    const CLICKABLE = 'button, [role="button"], [role="menuitem"], [role="option"], li, a';

    // Os botões do Classroom não têm id estável: acha pelo texto, em português ou inglês.
    // Procura nos nós de texto e sobe até o elemento clicável, porque o rótulo divide o botão
    // com o ícone (cujo nome também é texto: "add" + "Adicionar ou criar").
    function find(patterns, root = document) {
        const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
        for (let node = walker.nextNode(); node; node = walker.nextNode()) {
            const text = node.nodeValue.trim();
            if (!text || !patterns.some(p => p.test(text))) continue;
            const el = node.parentElement && node.parentElement.closest(CLICKABLE);
            if (el && visible(el)) return el;
        }
        for (const el of root.querySelectorAll("[aria-label]")) {
            if (visible(el) && patterns.some(p => p.test(el.getAttribute("aria-label").trim())))
                return el.closest(CLICKABLE) || el;
        }
        return null;
    }

    // Um clique de verdade no meio do elemento: eventos de ponteiro e de mouse, com coordenadas
    function pointerClick(el) {
        const box = el.getBoundingClientRect();
        const base = {
            // sem "view": dentro do Tampermonkey window é um invólucro e o construtor do evento recusa
            bubbles: true, cancelable: true, composed: true, button: 0,
            clientX: box.left + box.width / 2, clientY: box.top + box.height / 2,
        };
        const pointer = { pointerId: 1, pointerType: "mouse", isPrimary: true };
        el.dispatchEvent(new PointerEvent("pointerdown", { ...base, ...pointer, buttons: 1 }));
        el.dispatchEvent(new MouseEvent("mousedown", { ...base, buttons: 1 }));
        el.dispatchEvent(new PointerEvent("pointerup", { ...base, ...pointer, buttons: 0 }));
        el.dispatchEvent(new MouseEvent("mouseup", { ...base, buttons: 0 }));
        el.dispatchEvent(new MouseEvent("click", { ...base, buttons: 0 }));
    }

    function keyPress(el, key) {
        const code = key === " " ? "Space" : key;
        const init = { key, code, keyCode: key === "Enter" ? 13 : key === " " ? 32 : 40, bubbles: true, cancelable: true, composed: true };
        el.focus();
        el.dispatchEvent(new KeyboardEvent("keydown", init));
        el.dispatchEvent(new KeyboardEvent("keyup", init));
    }

    // Cada parte do Classroom reage a um tipo de acionamento: tenta um por vez e para no
    // primeiro que produzir o efeito esperado (worked devolve algo quando deu certo).
    async function activate(el, worked, what = "") {
        el.scrollIntoView({ block: "center" });
        const inner = el.querySelector("span, div") || el;
        const attempts = [
            ["click()", () => el.click()],
            ["ponteiro", () => pointerClick(el)],
            ["ponteiro no rótulo", () => pointerClick(inner)],
            ["Enter", () => keyPress(el, "Enter")],
            ["Espaço", () => keyPress(el, " ")],
            ["seta para baixo", () => keyPress(el, "ArrowDown")],
        ];
        for (const [name, attempt] of attempts) {
            const already = worked();
            if (already) return already;
            try {
                attempt();
            } catch (e) {
                log(`acionar ${what}: ${name} lançou erro`, String(e.message || e));
                continue;
            }
            const result = await waitFor(worked, 1200);
            if (result) {
                log(`acionar ${what}: funcionou com ${name}`);
                return result;
            }
        }
        log(`acionar ${what}: nenhuma tentativa funcionou`, snip(el));
        return null;
    }

    // Guarda o que a página tinha quando algo não funcionou; clicar no aviso copia, para mandar a quem conserta
    let report = "";
    function diagnose(step, ...elements) {
        const cut = el => el ? el.outerHTML.replace(/\s+/g, " ").slice(0, 700) : "(não achei)";
        const menus = [...document.querySelectorAll('[role="menu"], [role="listbox"], [role="menuitem"]')]
            .filter(visible).slice(0, 12).map(el => `${el.getAttribute("role")}: ${(el.innerText || "").trim().slice(0, 60)}`);
        const frames = [...document.querySelectorAll("iframe")].filter(visible).slice(0, 5).map(f => `iframe: ${(f.src || "").slice(0, 120)}`);
        report = [`supaco-classroom 1.4.3 · passo: ${step}`, location.pathname, ...elements.map(cut), "menus visíveis:", ...menus, ...frames].join("\n");
    }

    function banner(message, tone) {
        let box = document.getElementById("supaco-banner");
        if (!box) {
            box = document.createElement("div");
            box.id = "supaco-banner";
            box.style.cssText = "position:fixed;top:14px;left:50%;transform:translateX(-50%);z-index:2147483647;" +
                "padding:10px 18px;border-radius:999px;font:500 14px/1.3 'Google Sans',Roboto,Arial,sans-serif;" +
                "color:#fff;box-shadow:0 4px 14px rgba(0,0,0,.3);max-width:80vw;text-align:center;cursor:pointer";
            box.title = "Clique para fechar";
            box.addEventListener("click", () => {
                // com diagnóstico guardado, o clique copia antes de fechar
                if (report && navigator.clipboard) navigator.clipboard.writeText(report).catch(() => {});
                box.remove();
            });
            document.documentElement.appendChild(box);
        }
        box.style.background = tone === "error" ? "#b3261e" : tone === "ok" ? "#146c2e" : tone === "wait" ? "#8a5a00" : "#1f1f1f";
        box.textContent = message;
    }

    // Um item do menu "Adicionar ou criar" (só vale dentro de um menu aberto: são palavras comuns)
    const menuItem = patterns => () => {
        for (const menu of document.querySelectorAll('[role="menu"], [role="listbox"]')) {
            const item = visible(menu) && find(patterns, menu);
            if (item) return item;
        }
        const loose = find(patterns);
        return loose && loose.matches('[role="menuitem"], [role="option"], li') ? loose : null;
    };
    const addButton = () => find([/^Adicionar ou criar$/i, /^Add or create$/i]);

    // ── Arquivos ─────────────────────────────────────────────────────────────────
    const hasText = text => {
        const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
        for (let node = walker.nextNode(); node; node = walker.nextNode())
            if (node.nodeValue.includes(text)) return true;
        return false;
    };
    const pickerFrame = () => [...document.querySelectorAll("iframe")].find(f => visible(f) && /picker/.test(f.src || ""));

    async function attachFiles(files) {
        const names = files.map(f => f.name);
        log("arquivos baixados do supaco", files.map(f => ({ nome: f.name, bytes: f.size, tipo: f.type })));
        if (files.some(f => f.size < 1024)) return fail("o arquivo chegou vazio do supaco (" + files.map(f => f.size).join(", ") + " bytes)");
        // o que o seletor mostra logo depois: é assim que se vê por que um upload "pisca" e some
        const watchAfter = async how => {
            let waited = 0;
            for (const ms of [500, 1500, 3000, 6000, 10000]) {
                await sleep(ms - waited);
                waited = ms;
                const text = (document.body.innerText || "").replace(/\s+/g, " ").trim();
                log(`seletor ${ms / 1000}s depois (${how})`, {
                    texto: text.slice(0, 400),
                    progresso: !!document.querySelector('[role="progressbar"]'),
                    alertas: [...document.querySelectorAll('[role="alert"], [aria-live]')].map(a => (a.innerText || "").trim()).filter(Boolean).slice(0, 4),
                    campos: document.querySelectorAll('input[type="file"]').length,
                });
            }
        };
        const pending = files.filter(f => !hasText(f.name.replace(/\.[^.]+$/, "")));
        if (pending.length === 0) return "";

        const add = await waitFor(addButton);
        if (!add) return "o botão Adicionar ou criar";

        // o pedido fica à espera do seletor: ele abre noutra página, que não enxerga esta
        store.set(DONE, null);
        store.set(UPLOAD, { files: pending, until: Date.now() + 3 * 60000, log: logURL });
        log("botão Adicionar ou criar", snip(add, 900));

        const item = await activate(add, menuItem([/^Arquivo$/i, /^File$/i]), "Adicionar ou criar");
        if (item) log("item Arquivo", snip(item));
        const opened = item && await activate(item, pickerFrame, "Arquivo");
        log("quadros depois de Arquivo", [...document.querySelectorAll("iframe")].map(f => `${visible(f) ? "visível" : "oculto"} ${(f.src || "").slice(0, 140)}`));
        if (!opened) {
            diagnose("arquivo", add, item);
            banner("Supaco: clique em Adicionar ou criar → Arquivo que eu envio o PDF.", "wait");
        }

        const done = await waitFor(() => store.get(DONE), 120000);
        store.set(UPLOAD, null);
        if (!done) return "o seletor de arquivos (esperei 2 minutos)";
        if (!done.ok) return `o arquivo para enviar (${done.error})`;

        banner("Supaco: enviando o arquivo…");
        const attached = await waitFor(() => names.every(n => hasText(n.replace(/\.[^.]+$/, ""))) && !pickerFrame(), 90000);
        return attached ? "" : "o arquivo na lista de anexos depois do envio";
    }

    // ── Links ────────────────────────────────────────────────────────────────────
    const isAttached = link => [...document.querySelectorAll("a[href]")]
        .some(a => a.href.includes(link) || a.href.includes(encodeURIComponent(link)));
    const linkDialog = () => [...document.querySelectorAll('[role="dialog"]')]
        .find(d => visible(d) && [...d.querySelectorAll("input")].some(i => visible(i) && ["text", "url", ""].includes(i.type)));

    // Preenche a janela "Adicionar link" e confirma. Devolve "" ou o que faltou.
    async function fillDialog(dialog, link) {
        const input = [...dialog.querySelectorAll("input")].find(i => visible(i) && ["text", "url", ""].includes(i.type));
        if (!input) return "o campo do link";

        // o campo é controlado pelo framework da página: só o setter nativo + evento faz o valor valer
        input.focus();
        Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value").set.call(input, link);
        input.dispatchEvent(new InputEvent("input", { bubbles: true, composed: true, inputType: "insertFromPaste", data: link }));
        input.dispatchEvent(new Event("change", { bubbles: true }));

        const confirm = await waitFor(() => {
            const button = find([/^Adicionar link$/i, /^Add link$/i, /^Adicionar$/i, /^Add$/i], dialog);
            return button && button.matches("button, [role=button]") && enabled(button) ? button : null;
        }, 6000);
        if (!confirm) return "o botão Adicionar link";

        const closed = await activate(confirm, () => !visible(dialog) || !document.contains(dialog), "Adicionar link");
        return closed ? "" : "a confirmação do link";
    }

    // Devolve "" quando anexou, ou o nome do passo que não achou (vai no aviso, para dar para consertar)
    async function attachLink(link) {
        if (isAttached(link)) return "";

        const add = await waitFor(addButton);
        if (!add) return "o botão Adicionar ou criar";

        let dialog = null;
        log("botão Adicionar ou criar", snip(add, 900));
        const item = await activate(add, menuItem([/^Link$/i]), "Adicionar ou criar");
        if (item) dialog = await activate(item, linkDialog, "Link");

        if (!dialog) {
            // O Classroom não aceitou o clique simulado: a pessoa abre o menu, o resto continua automático
            diagnose("link", add, item);
            banner("Supaco: clique em Adicionar ou criar → Link que eu preencho e confirmo.", "wait");
            dialog = await waitFor(linkDialog, 120000);
            if (!dialog) return "a janela de adicionar link (esperei 2 minutos)";
            banner("Supaco: anexando o link da atividade…");
        }
        return fillDialog(dialog, link);
    }

    async function run(job) {
        const files = (job && job.files) || [];
        const links = (job && job.links) || [];
        if (files.length + links.length === 0) return;
        // o pedido vale só para a atividade para a qual foi feito
        if (job.work && !location.pathname.includes(job.work)) return;
        if (window.supacoRunning) return;
        window.supacoRunning = true;
        logURL = job.log || "";
        log("pedido recebido", { arquivos: files.map(f => f.name), links, pagina: location.pathname });

        banner("Supaco: anexando a entrega da atividade…");
        await waitFor(() => find([/^Adicionar ou criar$/i, /^Add or create$/i, /^Cancelar envio$/i, /^Unsubmit$/i]), 25000);
        if (find([/^Cancelar envio$/i, /^Unsubmit$/i])) {
            sessionStorage.removeItem(KEY);
            banner("Supaco: esta atividade já foi entregue.", "ok");
            return;
        }

        const fail = missing => {
            sessionStorage.removeItem(KEY);
            if (!report) diagnose(missing);
            log("não achei", missing);
            banner(`Supaco: não achei ${missing}. Anexe à mão (a pasta de entrega está aberta e o link, copiado). Clique aqui para copiar o diagnóstico.`, "error");
        };
        if (files.length > 0) {
            const missing = await attachFiles(files);
            if (missing) return fail(missing);
        }
        for (const link of links) {
            const missing = await attachLink(link);
            if (missing) return fail(missing);
        }
        sessionStorage.removeItem(KEY);

        const turnIn = await waitFor(() => find([/^Entregar$/i, /^Turn in$/i, /^Hand in$/i]), 8000);
        if (turnIn) {
            turnIn.scrollIntoView({ block: "center" });
            turnIn.style.outline = "3px solid #146c2e";
            turnIn.style.outlineOffset = "3px";
        }
        if (job.submit && turnIn) return submitWork(turnIn, files, links);
        log("anexado; parei antes do Entregar");
        const what = [files.length > 0 ? "arquivo" : "", links.length > 0 ? "link" : ""].filter(Boolean).join(" e ");
        banner(`Supaco: ${what} ${files.length > 0 && links.length > 0 ? "anexados" : "anexado"}. Confira e clique em Entregar.`, "ok");
    }

    // Botão "Enviar" da ilha: depois de anexar, clica em Entregar e confirma no diálogo.
    // O supaco confere pelo Classroom em seguida; aqui só se confirma pela própria página.
    const TURNED_IN = [/^Cancelar envio$/i, /^Unsubmit$/i];
    function dialogTurnIn() {
        for (const dialog of document.querySelectorAll('[role="dialog"], [role="alertdialog"]')) {
            if (!visible(dialog)) continue;
            const button = find([/^Entregar$/i, /^Turn in$/i, /^Hand in$/i], dialog);
            if (button && enabled(button)) return button;
        }
        return null;
    }
    async function submitWork(turnIn, files, links) {
        banner("Supaco: anexado. Entregando…");
        log("enviando sozinho");
        await waitFor(() => enabled(turnIn), 8000);
        const confirm = await activate(turnIn, () => dialogTurnIn() || find(TURNED_IN), "Entregar");
        if (!confirm) {
            log("não consegui abrir a confirmação da entrega", snip(turnIn));
            banner("Supaco: anexei, mas não consegui clicar em Entregar. Clique você.", "error");
            return;
        }
        if (!find(TURNED_IN)) {
            await activate(confirm, () => find(TURNED_IN), "confirmar Entregar");
        }
        const done = await waitFor(() => find(TURNED_IN), 15000);
        log(done ? "entregue" : "cliquei em Entregar, mas a página não confirmou");
        banner(done ? "Supaco: atividade entregue ✓" : "Supaco: cliquei em Entregar; confira se a entrega saiu.", done ? "ok" : "error");
    }

    // Só aqui, com tudo definido: o seletor do Drive roda a sua metade; outros quadros param
    if (/\/picker/.test(location.pathname)) {
        if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", pickerSide);
        else pickerSide();
        return;
    }
    // Outros quadros do Classroom não interessam. Compara self com top: dentro do Tampermonkey
    // "window" é um invólucro, e compará-lo direto com top dá diferente até na página principal.
    try {
        if (window.self !== window.top) return;
    } catch (e) {
        return;
    }
    console.info("[supaco] script de entrega 1.4.3 ativo");

    // Um erro inesperado não pode deixar o aviso parado em "anexando…"
    const start = () => run(takeJob())
        .catch(e => {
            sessionStorage.removeItem(KEY);
            log("erro inesperado", String((e && e.stack) || e));
            banner(`Supaco: o script falhou (${String((e && e.message) || e).slice(0, 80)}). Anexe à mão: a pasta de entrega está aberta.`, "error");
        })
        .finally(() => { window.supacoRunning = false; });
    takeJob(); // lê o endereço antes que a página o reescreva
    if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", start);
    else start();
})();
