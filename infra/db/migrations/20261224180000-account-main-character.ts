import type { MigrationModule } from "@fm/shared/sequelize-migration";

// The character that an operator's parcels and gifts are sent as.
const migration: MigrationModule = {
    async up(queryInterface, Sequelize) {
        await queryInterface.addColumn("accounts", "main_character_id", {
            type: Sequelize.INTEGER,
            allowNull: true,
        });
    },

    async down(queryInterface) {
        await queryInterface.removeColumn("accounts", "main_character_id");
    },
};

export default migration;
