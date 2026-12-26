// The behavior of the pages. The Content-Security-Policy allows no scripts inside the HTML,
// so all of it is here.
//
// 1. English messages for the form checks of the browser, which would write them in the
//    language of the operating system. The server checks every form again.
//    A field with data-match="name" must repeat the value of the field with that name;
//    data-match-message is the text for a different value.
// 2. A notice about a failed htmx request. htmx ignores 4xx and 5xx answers, so without it
//    a refused delete looks as if nothing happened. An element with data-quiet (the clock)
//    reports nothing.
// 3. No typed password stays in a page that the user has left.

// messageFor returns the text for the first failed check of a field, or "".
function messageFor(field) {
  const failed = field.validity;
  if (failed.valueMissing) return "Please fill out this field.";
  if (failed.typeMismatch) return "Enter a valid email address, for example name@example.com.";
  if (failed.badInput) return "Enter a number.";
  if (failed.tooShort) return `Use at least ${field.minLength} characters (now ${field.value.length}).`;
  if (failed.tooLong) return `Use at most ${field.maxLength} characters (now ${field.value.length}).`;
  if (failed.rangeUnderflow) return `Enter ${field.min} or more.`;
  if (failed.rangeOverflow) return `Enter ${field.max} or less.`;
  if (failed.stepMismatch) return "Use at most 2 decimal places."; // the step of a price is 0.01

  const { match, matchMessage } = field.dataset;
  if (match && field.value !== field.form.elements[match].value) return matchMessage;
  return "";
}

// check gives the message to the browser, which refuses to send a form with a message.
function check(field) {
  field.setCustomValidity(messageFor(field));
}

// "invalid" comes just before the browser shows a message. It does not bubble, so the
// listeners use the capture phase (true).
document.addEventListener("invalid", (event) => check(event.target), true);

// A new value needs a new check. It can also be the value that another field repeats. A
// password manager may send only one of the two events.
function onNewValue(event) {
  check(event.target);
  const repeated = event.target.form.querySelector("[data-match]");
  if (repeated) check(repeated);
}
document.addEventListener("input", onNewValue, true);
document.addEventListener("change", onNewValue, true);

// The Back button can bring a page back exactly as it was left. After a sign-out at a shared
// computer the next person would find the typed password there and could sign in with it.
window.addEventListener("pagehide", () => {
  for (const field of document.querySelectorAll("[type=password]")) field.value = "";
});

function removeNotice() {
  document.getElementById("notice")?.remove();
}

// showNotice shows text at the bottom of the window. textContent never runs markup.
function showNotice(text) {
  removeNotice();
  const message = document.createElement("span");
  message.textContent = text;
  const close = document.createElement("button");
  close.type = "button";
  close.className = "button small secondary";
  close.textContent = "Close";
  close.addEventListener("click", removeNotice);
  const notice = document.createElement("div");
  notice.id = "notice";
  notice.className = "alert error notice";
  notice.setAttribute("role", "alert");
  notice.append(message, close);
  document.body.append(notice);
}

function isQuiet(event) {
  return event.target.closest("[data-quiet]");
}

document.addEventListener("htmx:beforeRequest", (event) => {
  if (!isQuiet(event)) removeNotice();
});

document.addEventListener("htmx:sendError", (event) => {
  if (!isQuiet(event)) showNotice("The server does not answer. Check your connection and try again.");
});

// The server explains a refused action (4xx) in plain text. Other answers, such as a 500
// or the page of a proxy, get a general text.
document.addEventListener("htmx:responseError", (event) => {
  if (isQuiet(event)) return;
  const xhr = event.detail.xhr;
  const isText = xhr.getResponseHeader("Content-Type")?.startsWith("text/plain");
  const reason = xhr.status < 500 && isText && xhr.responseText.trim();
  showNotice(reason || `The server could not complete the request (error ${xhr.status}). Try again.`);
});
