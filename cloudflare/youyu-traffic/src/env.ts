export interface Env extends Cloudflare.Env {
  REGISTRATION_PASSPHRASE: string;
  ADMIN_TOKEN?: string;
}
