import { randomBytes } from 'node:crypto';
import { readFileSync, writeFileSync } from 'node:fs';
const template = readFileSync(new URL('.env.example', import.meta.url), 'utf8');
const config = template.replace(/^(POSTGRES_PASSWORD|ADMIN_PASSWORD|MEILI_MASTER_KEY|ENCRYPTION_KEY)=$/gm,
 (_, key) => key + '=' + randomBytes(32).toString('hex'));
writeFileSync(new URL('.env', import.meta.url), config, { flag:'wx', mode:0o600 });
