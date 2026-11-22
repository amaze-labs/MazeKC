// SPDX-License-Identifier: AGPL-3.0-or-later
/**
 * How loud a Warning event's reason tag is. Events carry no state from the
 * server, only a type; among warnings, a crash or a kill is graver than a
 * probe or a mount, and the tag's soft colour says which.
 */
const GRAVE = /backoff|crash|oom|kill|evict|^failed$|^error$/i

export const reasonTone = (reason: string): 'bad' | 'warn' => (GRAVE.test(reason) ? 'bad' : 'warn')
