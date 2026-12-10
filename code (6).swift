import SwiftUI
import MapKit

struct Track: Identifiable, Codable {
    let id: String
    let callsign: String
    let sidc: String
    let affiliation: String
    let lat: Double
    let lon: Double
    let heading: Double
    let speed: Double
    let sensor_range: Double
    let jammed: Bool
    let signal_qual: Int

    var coordinate: CLLocationCoordinate2D {
        CLLocationCoordinate2D(latitude: lat, longitude: lon)
    }
}

struct DataLinkEdge: Identifiable, Codable {
    var id: String { "\(from_id)-\(to_id)" }
    let from_id: String
    let to_id: String
    let quality: Int
}

struct TacticalFrame: Codable {
    let timestamp: Int64
    let tracks: [Track]
    let links: [DataLinkEdge]?
}

@MainActor
class C4ILinkClient: ObservableObject {
    @Published var tracks: [Track] = []
    @Published var links: [DataLinkEdge] = []
    @Published var connected = false
    private var ws: URLSessionWebSocketTask?

    func connect() {
        let url = URL(string: "ws://localhost:8080/ws")!
        ws = URLSession(configuration: .default).webSocketTask(with: url)
        ws?.resume()
        connected = true
        listen()
    }

    private func listen() {
        ws?.receive { [weak self] result in
            switch result {
            case .success(let msg):
                if case .string(let text) = msg,
                   let data = text.data(using: .utf8),
                   let frame = try? JSONDecoder().decode(TacticalFrame.self, from: data) {
                    Task { @MainActor in
                        self?.tracks = frame.tracks
                        self?.links = frame.links ?? []
                    }
                }
                self?.listen()
            case .failure:
                Task { @MainActor in self?.connected = false }
            }
        }
    }

    // 前線から敵部隊の発見報告（SPOT REPORT）を送信し、全端末のCOPに即座に可視化させる
    func sendSpotReport(coord: CLLocationCoordinate2D) {
        let unitNum = Int.random(in: 10...99)
        let payload: [String: Any] = [
            "type": "SPOT_REPORT",
            "payload": [
                "id": "HOSTILE-\(unitNum)",
                "callsign": "BOGEY-\(unitNum)",
                "sidc": "SHAPMF----", // Hostile Fighter
                "affiliation": "HOSTILE",
                "lat": coord.latitude,
                "lon": coord.longitude,
                "heading": Double.random(in: 0...359),
                "speed": 220.0,
                "sensor_range": 8000.0
            ]
        ]
        if let data = try? JSONSerialization.data(withJSONObject: payload),
           let str = String(data: data, encoding: .utf8) {
            ws?.send(.string(str)) { _ in }
        }
    }
}

struct TacticalFieldView: View {
    @StateObject private var client = C4ILinkClient()
    @State private var camera: MapCameraPosition = .region(
        MKCoordinateRegion(
            center: CLLocationCoordinate2D(latitude: 34.44, longitude: 135.24),
            span: MKCoordinateSpan(latitudeDelta: 0.25, longitudeDelta: 0.25)
        )
    )
    @State private var currentCenter = CLLocationCoordinate2D(latitude: 34.44, longitude: 135.24)

    var body: some View {
        ZStack {
            Map(position: $camera) {
                // 1. センサー索敵範囲＆ジャミング領域の可視化
                ForEach(client.tracks) { t in
                    if t.sensor_range > 0 {
                        MapCircle(center: t.coordinate, radius: t.sensor_range)
                            .foregroundStyle(t.affiliation == "JAMMER" ? Color.red.opacity(0.18) : Color.cyan.opacity(0.12))
                            .stroke(t.affiliation == "JAMMER" ? Color.red : Color.cyan, lineWidth: 1)
                    }
                }

                // 2. 味方ユニット間のデータリンク通信線の可視化
                ForEach(client.links) { edge in
                    if let from = client.tracks.first(where: { $0.id == edge.from_id }),
                       let to = client.tracks.first(where: { $0.id == edge.to_id }) {
                        MapPolyline(coordinates: [from.coordinate, to.coordinate])
                            .stroke(edge.quality < 60 ? Color.orange : Color.green, lineWidth: 2)
                    }
                }

                // 3. ユニットアイコンとステータスバッジ
                ForEach(client.tracks) { t in
                    Annotation(t.callsign, coordinate: t.coordinate) {
                        VStack(spacing: 2) {
                            Image(systemName: iconName(for: t.affiliation))
                                .font(.title2)
                                .foregroundStyle(color(for: t.affiliation))
                                .rotationEffect(.degrees(t.heading))
                            Text("\(t.callsign) \(t.jammed ? "⚠️JAM" : "\(t.signal_qual)%")")
                                .font(.system(size: 10, weight: .bold, design: .monospaced))
                                .padding(.horizontal, 4)
                                .background(t.jammed ? Color.red.opacity(0.85) : Color.black.opacity(0.75))
                                .foregroundStyle(.white)
                                .cornerRadius(4)
                        }
                    }
                }
            }
            .mapStyle(.imagery(elevation: .realistic))
            .onMapCameraChange { context in
                currentCenter = context.region.center
            }

            // 中央の照準レティクル（敵報告座標の指定用）
            Image(systemName: "plus")
                .font(.title2)
                .foregroundStyle(.yellow.opacity(0.8))

            // 上下HUDオーバーレイ
            VStack {
                HStack {
                    Circle().fill(client.connected ? .green : .red).frame(width: 10, height: 10)
                    Text("EDGE TACTICAL TERMINAL // \(client.tracks.count) TRACKS")
                        .font(.caption.monospaced().bold())
                    Spacer()
                }
                .padding(10)
                .background(.ultraThinMaterial)

                Spacer()

                Button(action: {
                    client.sendSpotReport(coord: currentCenter)
                }) {
                    Label("レティクル位置に敵機を報告 (SPOT REPORT)", systemImage: "scope")
                        .font(.subheadline.bold())
                        .padding()
                        .frame(maxWidth: .infinity)
                        .background(Color.red.opacity(0.9))
                        .foregroundStyle(.white)
                        .cornerRadius(10)
                }
                .padding()
            }
        }
        .onAppear { client.connect() }
    }

    private func color(for aff: String) -> Color {
        switch aff {
        case "FRIENDLY": return .cyan
        case "JAMMER": return .purple
        default: return .red
        }
    }

    private func iconName(for aff: String) -> String {
        switch aff {
        case "FRIENDLY": return "airplane"
        case "JAMMER": return "dot.radiowaves.left.and.right"
        default: return "exclamationmark.triangle.fill"
        }
    }
}
