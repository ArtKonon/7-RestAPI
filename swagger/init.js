// Starts Swagger UI. It lives in a file because the Content-Security-Policy of the
// Swagger pages allows no inline script.
window.ui = SwaggerUIBundle({
  url: "/swagger/openapi.yaml",
  dom_id: "#swagger-ui",
  deepLinking: true,
  persistAuthorization: true,
  // No calls to the public validator: the specification is checked in development.
  validatorUrl: null,
});
