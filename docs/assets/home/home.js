(() => {
  document.querySelector("[data-copy]").addEventListener("click", async (e) => {
    const code = document.getElementById(e.target.dataset.copy);
    try {
      await navigator.clipboard.writeText(code.textContent);
      e.target.textContent = "Copied";
    } catch {
      getSelection().selectAllChildren(code);
      e.target.textContent = "Selected";
    }
    setTimeout(() => (e.target.textContent = "Copy"), 1600);
  });
})();
