import type { MigrationModule } from "@fm/shared/sequelize-migration";

// Chat block is only the until timestamp; the boolean was always derived from it.
const migration: MigrationModule = {
    async up(queryInterface) {
        await queryInterface.removeColumn("accounts", "is_chat_blocked");
    },

    async down(queryInterface, Sequelize) {
        await queryInterface.addColumn("accounts", "is_chat_blocked", {
            type: Sequelize.BOOLEAN,
            allowNull: false,
            defaultValue: false,
        });
    },
};

export default migration;
