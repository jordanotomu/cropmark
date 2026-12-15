// The page works without this file: the form loads /?url=… and the server
// draws the answer. This keeps the page in place while a check runs, and adds
// the copy buttons.
(() => {
  const main = document.getElementById("main");
  const form = document.querySelector(".bar form");
  const input = form.elements.url;
  const button = form.querySelector("button");
  const status = document.getElementById("status");
  const home = document.body.dataset.title;
  let running = null;

  const hostOf = (link) => {
    try {
      return new URL(link.includes("://") ? link : `https://${link}`).hostname || link;
    } catch {
      return link;
    }
  };

  const say = (text) => { status.textContent = text; };

  const setInvalid = (on) => {
    if (on) {
      input.setAttribute("aria-invalid", "true");
      input.setAttribute("aria-describedby", "headline");
    } else {
      input.removeAttribute("aria-invalid");
      input.removeAttribute("aria-describedby");
    }
  };

  const sizes = new ResizeObserver((entries) => {
    for (const e of entries) e.target.style.setProperty("--proof-height", `${Math.ceil(e.borderBoxSize[0].blockSize)}px`);
  });

  const ready = () => {
    sizes.disconnect();
    for (const proof of main.querySelectorAll(".proof-in")) sizes.observe(proof);
    for (const b of main.querySelectorAll("[data-copy]")) b.hidden = false;
  };

  // show swaps in markup the server has already escaped.
  const show = (html) => {
    main.innerHTML = html;
    ready();
    const headline = document.getElementById("headline");
    document.title = input.value ? `${headline.textContent} cropmark` : home;
    return headline;
  };

  const waiting = (link) => {
    main.replaceChildren(document.getElementById("checking").content.cloneNode(true));
    main.querySelector("[data-host]").textContent = hostOf(link);
    main.setAttribute("aria-busy", "true");
    button.setAttribute("aria-disabled", "true");
    button.textContent = "Checking";
    say(`Checking ${hostOf(link)}`);
    window.scrollTo(0, 0);
    return setTimeout(() => {
      const note = main.querySelector("[data-wait]");
      if (note) note.textContent = `${hostOf(link)} is slow to answer. This stops by itself after 20 seconds.`;
    }, 5000);
  };

  const check = async (link, { push }) => {
    if (running) running.abort();
    const mine = (running = new AbortController());
    const address = link ? `/?url=${encodeURIComponent(link)}` : "/";
    setInvalid(false);
    const timer = link ? waiting(link) : 0;
    let html;
    let bad = false;
    try {
      const response = await fetch(address, { headers: { "X-Cropmark-Part": "main" }, signal: mine.signal });
      html = await response.text();
      bad = response.headers.get("X-Cropmark-Read") === "no";
    } catch {
      if (mine.signal.aborted) return;
    } finally {
      clearTimeout(timer);
    }
    if (mine !== running) return;
    running = null;
    main.removeAttribute("aria-busy");
    button.removeAttribute("aria-disabled");
    button.textContent = "Check link";
    if (push) history.pushState({}, "", address);
    if (html === undefined) {
      const headline = document.getElementById("headline");
      headline.textContent = "The check did not finish.";
      main.querySelector("[data-wait]").textContent = "The connection to cropmark dropped. Check that you are online, then try again.";
      main.querySelector(".side").replaceChildren();
      headline.focus();
      return;
    }
    const headline = show(html);
    setInvalid(bad);
    say("");
    headline.focus({ preventScroll: true });
  };

  form.addEventListener("submit", (event) => {
    event.preventDefault();
    const link = input.value.trim();
    if (link) check(link, { push: true });
  });

  window.addEventListener("popstate", () => {
    const link = new URLSearchParams(location.search).get("url") || "";
    input.value = link;
    check(link, { push: false });
  });

  main.addEventListener("click", async (event) => {
    const b = event.target.closest("[data-copy]");
    if (!b) return;
    try {
      await navigator.clipboard.writeText(b.dataset.copy);
      b.textContent = "Copied";
      say("Tags copied");
    } catch {
      b.textContent = "Not copied";
      say("The browser did not allow copying. Select the tags and copy them instead.");
    }
    setTimeout(() => { b.textContent = "Copy tags"; }, 2000);
  });

  ready();
})();
