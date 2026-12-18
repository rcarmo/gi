// The v4 Explorer uses Piclaw's chunk endpoint by default. Keep its batch
// progress UI, but send each file through Gi's native workspace upload API.
export { uploadFileBatch } from './ui/upload-transfers.js';
export { uploadWorkspaceFile } from './api.js';
