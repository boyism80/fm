const EPOCH_MS = 1767225600000;
const SEQUENCE_BITS = 12n;
const NODE_BITS = 10n;
const SEQUENCE_LIMIT = 1 << 12;
// The last server number of every world, which core/uniqueid keeps free of cash shops.
const ADMIN_SERVER = 31;

/** Makes the serials of items and the ids of requests, in the layout of core/uniqueid. */
export class UniqueIds {
    private ms = 0;
    private sequence = 0;

    next(worldId: number): string {
        const now = Math.max(Date.now() - EPOCH_MS, this.ms);
        this.sequence = now === this.ms ? this.sequence + 1 : 0;
        this.ms = now;
        if (this.sequence === SEQUENCE_LIMIT) {
            this.ms += 1;
            this.sequence = 0;
        }
        const node = BigInt((worldId << 5) | ADMIN_SERVER);
        return String(
            (BigInt(this.ms) << (NODE_BITS + SEQUENCE_BITS)) | (node << SEQUENCE_BITS) | BigInt(this.sequence),
        );
    }
}
