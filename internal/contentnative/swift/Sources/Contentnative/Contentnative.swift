import Foundation
import Vision
import Translation

func makeInterpreter() throws -> any Interpreter { LocalInterpreter() }

final class LocalInterpreter: Interpreter {
    func readDocument(png: Data, language: String) async throws -> Document {
        guard #available(macOS 26.0, *) else { throw NativeError.unsupported }
        var request = RecognizeDocumentsRequest()
        request.textRecognitionOptions.automaticallyDetectLanguage = language.isEmpty
        if !language.isEmpty {
            request.textRecognitionOptions.recognitionLanguages = [Locale.Language(identifier: language)]
        }
        let pages = try await request.perform(on: png).map(\.document)
        return Document(
            text: pages.map { $0.text.transcript }.joined(separator: "\n\n"),
            title: pages.first?.title?.transcript ?? "",
            paragraphs: pages.flatMap { $0.paragraphs.map(\.transcript) },
            tables: pages.flatMap(\.tables).compactMap(Self.makeTable)
        )
    }

    @available(macOS 26.0, *)
    private static func makeTable(_ table: DocumentObservation.Container.Table) -> Table? {
        let rows = table.rows.count
        let columns = table.columns.count
        guard rows > 0, columns > 0, rows <= 10_000, columns <= 256, rows * columns <= 100_000 else { return nil }
        var cells: [Cell] = []
        for row in 0..<rows {
            for col in 0..<columns {
                guard let cell = table.cell(row: row, col: col),
                      cell.rowRange.lowerBound == row, cell.columnRange.lowerBound == col else { continue }
                cells.append(Cell(row: row, column: col, rowSpan: cell.rowRange.count, columnSpan: cell.columnRange.count,
                                  text: cell.content.text.transcript))
            }
        }
        return Table(rows: rows, columns: columns, cells: cells)
    }

    func translate(text: String, source: String, target: String) async throws -> String {
        guard #available(macOS 26.0, *) else { throw NativeError.unsupported }
        let from = Locale.Language(identifier: source)
        let to = Locale.Language(identifier: target)
        let session = TranslationSession(installedSource: from, target: to)
        do {
            return try await session.translate(text).targetText
        } catch TranslationError.notInstalled {
            throw ContentnativeError.modelsMissing
        } catch TranslationError.unsupportedLanguagePairing {
            throw ContentnativeError.languagePair
        } catch TranslationError.unsupportedSourceLanguage {
            throw ContentnativeError.languagePair
        } catch TranslationError.unsupportedTargetLanguage {
            throw ContentnativeError.languagePair
        }
    }
}
