// Page helpers. The pages allow no inline scripts (Content-Security-Policy), so all
// page behavior lives here.
//
// 1. English messages for the browser's own form checks. Without them the browser
//    writes them in the language of the operating system. The server checks every
//    form again and answers in English, so this only changes the wording.
//    A field with data-match="other-name" must have the same value as that field of
//    the same form; data-match-message gives the text of that error.
// 2. A button with data-fill-target="field-id" and data-fill-value="text" puts the
//    text into that field.
// 3. A message for a failed htmx request. htmx itself ignores 4xx and 5xx answers, so
//    without it a refused delete looks as if nothing happened. An element with
//    data-quiet (the clock) reports nothing.
(function () {
  "use strict";

  function plural(count, word) {
    return count + " " + word + (count === 1 ? "" : "s");
  }

  // stepMessage describes a step such as "0.01" as a number of decimal places.
  function stepMessage(field) {
    var places = /^0\.(0*)1$/.exec(field.step);
    if (places) {
      return "Use at most " + plural(places[1].length + 1, "decimal place") + ".";
    }
    return "Enter a multiple of " + field.step + ".";
  }

  // builtInMessage gives the English text for the first failed built-in check.
  function builtInMessage(field) {
    var v = field.validity;
    if (v.valueMissing) {
      if (field.type === "checkbox") return "Check this box to continue.";
      if (field.type === "radio" || field.tagName === "SELECT") return "Select one of the options.";
      return "Please fill out this field.";
    }
    if (v.typeMismatch) {
      if (field.type === "email") return "Enter a valid email address, for example name@example.com.";
      if (field.type === "url") return "Enter a full web address, for example https://example.com.";
      return "Enter a valid value.";
    }
    if (v.badInput) return field.type === "number" ? "Enter a number." : "Enter a valid value.";
    if (v.tooShort) return "Use at least " + plural(field.minLength, "character") + " (now " + field.value.length + ").";
    if (v.tooLong) return "Use at most " + plural(field.maxLength, "character") + " (now " + field.value.length + ").";
    if (v.rangeUnderflow) return "Enter " + field.min + " or more.";
    if (v.rangeOverflow) return "Enter " + field.max + " or less.";
    if (v.stepMismatch) return stepMessage(field);
    if (v.patternMismatch) return field.title || "Use the requested format.";
    return "Enter a valid value.";
  }

  // matchMessage returns the data-match error of field, or "" when there is none.
  function matchMessage(field) {
    var name = field.getAttribute("data-match");
    if (!name || !field.form || field.value === "") return "";
    var other = field.form.elements.namedItem(name);
    if (!other || other.value === field.value) return "";
    return field.getAttribute("data-match-message") || "The values do not match.";
  }

  function isField(target) {
    return target && typeof target.setCustomValidity === "function" && target.validity;
  }

  // A changed value clears the old message: a built-in message is set again only when
  // the browser reports the field as invalid. The data-match fields that point at
  // the changed field are checked again too.
  function onChange(event) {
    var field = event.target;
    if (!isField(field)) return;
    field.setCustomValidity(matchMessage(field));
    if (!field.form || !field.name) return;
    var fields = field.form.elements;
    for (var i = 0; i < fields.length; i++) {
      if (isField(fields[i]) && fields[i].getAttribute("data-match") === field.name) {
        fields[i].setCustomValidity(matchMessage(fields[i]));
      }
    }
  }

  // The browser fires "invalid" before it shows its message, so the text set here is
  // the text the visitor sees. "invalid" does not bubble: listen in the capture phase.
  function onInvalid(event) {
    var field = event.target;
    if (!isField(field)) return;
    field.setCustomValidity(matchMessage(field));
    if (!field.validity.valid && !field.validity.customError) {
      field.setCustomValidity(builtInMessage(field));
    }
  }

  // onFill copies data-fill-value into the target field and reports the change, so
  // the checks above see the new value.
  function onFill(event) {
    var button = event.target.closest ? event.target.closest("[data-fill-target]") : null;
    if (!button) return;
    var field = document.getElementById(button.getAttribute("data-fill-target"));
    if (!field) return;
    field.value = button.getAttribute("data-fill-value") || "";
    field.dispatchEvent(new Event("input", { bubbles: true }));
  }

  function removeNotice() {
    var notice = document.getElementById("notice");
    if (notice) notice.remove();
  }

  // showNotice shows text at the bottom of the window. textContent never runs markup.
  function showNotice(text) {
    removeNotice();
    var notice = document.createElement("div");
    notice.id = "notice";
    notice.className = "alert error notice";
    notice.setAttribute("role", "alert");
    var message = document.createElement("span");
    message.textContent = text;
    var close = document.createElement("button");
    close.type = "button";
    close.className = "button small secondary";
    close.textContent = "Close";
    close.addEventListener("click", removeNotice);
    notice.appendChild(message);
    notice.appendChild(close);
    document.body.appendChild(notice);
  }

  function isQuiet(event) {
    var element = event.detail && event.detail.elt;
    return Boolean(element && element.closest && element.closest("[data-quiet]"));
  }

  // The server explains a refused action (4xx) in plain text. Other answers, such as a
  // 500 or the page of a proxy, get a general message.
  function onResponseError(event) {
    if (isQuiet(event)) return;
    var xhr = event.detail.xhr;
    var type = xhr.getResponseHeader("Content-Type") || "";
    var explained = xhr.status < 500 && type.indexOf("text/plain") === 0 && xhr.responseText.trim();
    showNotice(explained || "The server could not complete the request (error " + xhr.status + "). Try again.");
  }

  function onSendError(event) {
    if (isQuiet(event)) return;
    showNotice("The server does not answer. Check your connection and try again.");
  }

  function onBeforeRequest(event) {
    if (!isQuiet(event)) removeNotice();
  }

  document.addEventListener("htmx:beforeRequest", onBeforeRequest);
  document.addEventListener("htmx:responseError", onResponseError);
  document.addEventListener("htmx:sendError", onSendError);

  document.addEventListener("input", onChange, true);
  document.addEventListener("change", onChange, true);
  document.addEventListener("invalid", onInvalid, true);
  document.addEventListener("click", onFill);
})();
