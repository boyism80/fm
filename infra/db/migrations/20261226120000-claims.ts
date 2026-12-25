import type { MigrationModule } from "@fm/shared/sequelize-migration";

// Reports that characters filed against others, with the names they had at that time.
const migration: MigrationModule = {
    async up(queryInterface, Sequelize) {
        await queryInterface.createTable("claims", {
            id: { type: Sequelize.INTEGER, autoIncrement: true, primaryKey: true },
            world_id: { type: Sequelize.INTEGER, allowNull: false },
            claimant_account_id: { type: Sequelize.INTEGER, allowNull: false },
            claimant_character_id: { type: Sequelize.INTEGER, allowNull: false },
            claimant_name: { type: Sequelize.STRING(32), allowNull: false },
            target_account_id: { type: Sequelize.INTEGER, allowNull: false },
            target_character_id: { type: Sequelize.INTEGER, allowNull: false },
            target_name: { type: Sequelize.STRING(32), allowNull: false },
            kind: { type: Sequelize.SMALLINT, allowNull: false },
            description: { type: Sequelize.TEXT, allowNull: false },
            chat_log: { type: Sequelize.TEXT, allowNull: true },
            channel_id: { type: Sequelize.INTEGER, allowNull: false },
            map_id: { type: Sequelize.INTEGER, allowNull: false },
            created_at: { type: Sequelize.DATE, allowNull: false, defaultValue: Sequelize.literal("NOW()") },
            verdict: { type: Sequelize.SMALLINT, allowNull: false, defaultValue: 0 },
            judged_by: { type: Sequelize.INTEGER, allowNull: true },
            judged_at: { type: Sequelize.DATE, allowNull: true },
        });
        await queryInterface.addIndex("claims", {
            fields: ["target_character_id", "created_at"],
            name: "idx_claims_target",
        });
        await queryInterface.addIndex("claims", {
            fields: ["claimant_character_id", "created_at"],
            name: "idx_claims_claimant",
        });
        await queryInterface.addIndex("claims", {
            fields: ["claimant_account_id", "verdict", "judged_at"],
            name: "idx_claims_claimant_account",
        });
        await queryInterface.addIndex("claims", {
            fields: ["verdict", "world_id"],
            name: "idx_claims_verdict",
        });
    },

    async down(queryInterface) {
        await queryInterface.dropTable("claims");
    },
};

export default migration;
