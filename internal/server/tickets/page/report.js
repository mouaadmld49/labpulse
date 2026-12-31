// Optional comfort: the page works without this file. It makes a photo smaller
// before sending it, which also removes the place where it was taken.
(function () {
  var form = document.querySelector("form");
  var file = document.getElementById("photo");
  if (!form || !file) return;
  var button = form.querySelector("button");

  function shrink(source, done) {
    var image = new Image();
    var url = URL.createObjectURL(source);
    image.onerror = function () { done(null); };
    image.onload = function () {
      URL.revokeObjectURL(url);
      var scale = Math.min(1, 1600 / Math.max(image.naturalWidth, image.naturalHeight));
      var canvas = document.createElement("canvas");
      canvas.width = Math.max(1, Math.round(image.naturalWidth * scale));
      canvas.height = Math.max(1, Math.round(image.naturalHeight * scale));
      var context = canvas.getContext("2d");
      context.fillStyle = "#fff";
      context.fillRect(0, 0, canvas.width, canvas.height);
      context.drawImage(image, 0, 0, canvas.width, canvas.height);
      canvas.toBlob(done, "image/jpeg", 0.8);
    };
    image.src = url;
  }

  file.addEventListener("change", function () {
    var original = file.files && file.files[0];
    if (!original) return;
    // Sending waits for the smaller photo, but never for long.
    var release = function () { button.disabled = false; };
    button.disabled = true;
    setTimeout(release, 8000);
    try {
      shrink(original, function (small) {
        release();
        // The person may have chosen another photo in the meantime.
        if (!small || small.size >= original.size || file.files[0] !== original) return;
        try {
          var box = new DataTransfer();
          box.items.add(new File([small], "photo.jpg", { type: "image/jpeg" }));
          file.files = box.files;
        } catch (e) { /* old browser: the original is sent */ }
      });
    } catch (e) { release(); }
  });

  form.addEventListener("submit", function () {
    button.disabled = true;
    button.textContent = button.getAttribute("data-sending");
  });
  // Coming back with the "previous" button must not leave it disabled.
  window.addEventListener("pageshow", function (event) {
    if (event.persisted) location.reload();
  });
})();
