// Requests shared by settings and chat. An uncertain start is only read by ID;
// the PAT is never retained or replayed by this service.
const rejected=new Set(["request","identity","forbidden","capacity","busy","cli_unavailable","cli_version_mismatch"]);
export async function startScionLogin(request,payload) {
  try {await request("/v1/platforms/scion/login",payload,undefined,15000);}
  catch(error){if(rejected.has(error.code))throw error;}
}
export function readScionLogin(request,identity,session_id) {
  return request("/v1/platforms/scion/status",{...identity,session_id});
}
export function scionLoginSucceeded(result) {return result.status==="succeeded" && !!result.cli_profile;}

export function scionPATURL(value) {
  try {
    const url=new URL(value);
    if(url.protocol==="https:" && !url.username && !url.password && url.pathname==="/" && !url.search && !url.hash && !/[\s\\?#]/.test(value))return `${url.origin}/profile?tab=tokens`;
  } catch {}
  return "";
}
