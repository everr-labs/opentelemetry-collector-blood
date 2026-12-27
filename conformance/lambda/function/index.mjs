// The function for the images with Node.js: one span, exported before it answers with the collector's status.
const body = JSON.stringify({ resourceSpans: [{ scopeSpans: [{ spans: [{ traceId: "5b8efff798038103d269b633813fc60c", spanId: "eee19b7ec3c1b174", name: "test" }] }] }] });

export const handler = async () => {
  const answer = await fetch("http://localhost:4318/v1/traces", { method: "POST", headers: { "Content-Type": "application/json" }, body });
  return { status: answer.status };
};
