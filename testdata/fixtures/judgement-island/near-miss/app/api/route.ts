// A route file's exports are called by the framework.
export async function GET(): Promise<Response> {
  return respond();
}

function respond(): Response {
  return new Response("ok");
}
