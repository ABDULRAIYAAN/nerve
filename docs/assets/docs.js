// Search and copy buttons. The pages work without this file.
const INDEX = /*INDEX*/[];

const box = document.getElementById("search");
const found = document.getElementById("found");
const list = document.getElementById("list");

// score says how well an entry fits the words, or 0 if one is missing.
function score(entry, words) {
  const title = entry.t.toLowerCase();
  const all = (title + " " + entry.p + " " + entry.w).toLowerCase();
  let total = 0;
  for (const w of words) {
    if (!all.includes(w)) return 0;
    total += title === w ? 100 : title.startsWith(w) ? 20 : title.includes(w) ? 10 : 1;
  }
  return total;
}

function search() {
  const words = box.value.toLowerCase().split(/\s+/).filter(Boolean);
  found.hidden = words.length === 0;
  list.hidden = words.length > 0;
  found.textContent = "";
  if (words.length === 0) return;
  const hits = INDEX.map((e) => [score(e, words), e]).filter(([s]) => s > 0);
  hits.sort((a, b) => b[0] - a[0]);
  for (const [, e] of hits.slice(0, 14)) {
    const a = document.createElement("a");
    a.href = e.h;
    a.textContent = e.t;
    if (e.p !== e.t) {
      const page = document.createElement("span");
      page.textContent = "in " + e.p;
      a.append(page);
    }
    const li = document.createElement("li");
    li.append(a);
    found.append(li);
  }
  if (hits.length === 0) {
    const li = document.createElement("li");
    li.className = "none";
    li.textContent = "Nothing found. Try a shorter word.";
    found.append(li);
  }
}

document.querySelector(".search").hidden = false;
box.addEventListener("input", search);
box.addEventListener("keydown", (e) => {
  const first = found.querySelector("a");
  if (e.key === "Enter" && first) first.click();
  if (e.key === "Escape") { box.value = ""; search(); }
});
document.addEventListener("keydown", (e) => {
  if (e.key === "/" && !/^(INPUT|TEXTAREA)$/.test(document.activeElement.tagName)) {
    e.preventDefault();
    box.focus();
  }
});
search(); // the browser may have kept the text from before

for (const bar of document.querySelectorAll(".file")) {
  const button = document.createElement("button");
  button.type = "button";
  button.textContent = "copy";
  button.addEventListener("click", async () => {
    try {
      await navigator.clipboard.writeText(bar.nextElementSibling.textContent + "\n");
      button.textContent = "copied";
    } catch {
      button.textContent = "couldn't copy";
    }
    setTimeout(() => { button.textContent = "copy"; }, 1500);
  });
  bar.append(button);
}
