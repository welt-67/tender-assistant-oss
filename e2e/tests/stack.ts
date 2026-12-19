import path from "node:path";

export const fixturesDir = process.env.FIXTURES_DIR ?? path.resolve(__dirname, "../../fixtures");
export const mailpitURL = process.env.MAILPIT_URL ?? "http://localhost:8025";
export const demoTender = "Erneuerung der Brandmeldeanlage Gesamtschule Rheinfeld-Süd";
export const demoTenderPDF = path.join(fixturesDir, "documents/DEMO-2027-BMA-014/Vergabeunterlagen.pdf");
