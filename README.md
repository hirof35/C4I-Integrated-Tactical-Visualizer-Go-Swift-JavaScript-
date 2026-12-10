# C4I Integrated Tactical Visualizer（Go / Swift / JavaScript）
Go・Swift・JavaScript の3言語を連携させ、戦術データリンク（Link-16 風）・センサー覆域・電子妨害（EW ジャミング）・前線偵察報告（SPOT REPORT）・指揮統制（C2 移動指令）をリアルタイムに可視化する C4I（Command, Control, Communications, Computers, and Intelligence）シミュレーターです。
システム構成
コンポーネント	言語・主な技術	役割
Tactical Core & Router	Go, gorilla/websocket	10Hz（100ms 周期）の移動演算、ジャミング距離判定による通信品質算出、味方間データリンク網の生成、WebSocket ブロードキャストと指令/偵察報告の集約
Command COP Console	HTML/JS, MapLibre GL JS, milsymbol, @turf/turf	司令部向け共通状況図（COP）。MIL-STD-2525 戦術シンボル、航跡トレイル、索敵/妨害エリア、データリンク線を描画し、ユニット選択と右クリック移動指令（COMMAND）を送信
Edge Tactical Terminal	Swift, SwiftUI, MapKit	前線部隊向け戦術端末。索敵/妨害円、通信リンク線、ジャミング警告 HUD を表示し、照準レティクル位置の敵発見報告（SPOT_REPORT）を即時送信
ディレクトリ構成例
c4i-visualizer/
├── go-core/
│   ├── go.mod
│   └── main.go               # 戦術シミュレーションエンジン & WebSocket サーバー
├── js-cop/
│   └── index.html            # 司令部 COP 可視化コンソール
└── swift-edge/
    └── TacticalFieldApp.swift # 前線エッジ端末ビュー（iOS / macOS SwiftUI）
セットアップと起動手順
1. Go 戦術サーバーの起動
go-core/ ディレクトリを作成し、Go ファイルを配置して起動します（デフォルト待受ポートは :8080、エンドポイントは /ws）。
mkdir -p go-core && cd go-core
go mod init c4i-sim
go get github.com/gorilla/websocket
# main.go を配置後
go run main.go
2. JavaScript 司令部 COP の起動
js-cop/index.html をブラウザで開きます。MapLibre GL JS・milsymbol・@turf/turf を CDN から読み込むため、初回表示時はインターネット接続が必要です。
3. Swift 前線端末の起動
Xcode で SwiftUI プロジェクト（iOS または macOS）を作成し、TacticalFieldView をルートビューとして組み込み、シミュレーターまたは実機でビルド・実行します。
実機・別端末から接続する場合の注意:
localhost は接続元端末自身を指すため、別 PC や iOS 実機から go-core へ接続する場合は、WebSocket 接続先（index.html の ws://localhost:8080/ws および TacticalFieldApp.swift の ws://localhost:8080/ws）を Go サーバーが稼働しているマシンのローカル IP アドレス（例: ws://192.168.1.10:8080/ws）に変更してください。
主な操作・シミュレーション挙動
初期配置: 大阪湾〜関西国際空港周辺に味方航空機 2 機（AWACS-OVERLORD、REAPER-01）と電子妨害源 1 基（RED-JAMMER）が配置された状態で開始します。
移動指令（JS → Go）: 司令部 COP 画面でユニットをクリックしてロック（[LOCKED]）し、地図上を右クリックすると該当ユニットの針路・速度が更新され、全クライアントへ反映されます。
敵発見報告（Swift → Go → 全端末）: Swift 端末の画面中央レティクルを目標地点へ合わせ、「レティクル位置に敵機を報告 (SPOT REPORT)」 を押すと BOGEY-XX が追加され、JS 側の COP にも赤系の戦術シンボルとして表示されます。
電子妨害と通信品質の可視化: 味方ユニットが RED-JAMMER の妨害半径（sensor_range）に近づくと jammed が有効になり、signal_qual が低下します。これに伴い、JS 画面では通信リンク線が緑からオレンジへ変化し、HUD に [JAMMED] 警告が表示されます。
通信プロトコル概要（WebSocket JSON）
サーバー → クライアント（10Hz 配信フレーム TacticalFrame）
timestamp: ミリ秒単位のタイムスタンプ
tracks: 各ユニットの座標（lat, lon）、方位（heading）、速度（speed）、MIL-STD-2525 コード（sidc）、所属（affiliation）、索敵/妨害半径（sensor_range）、妨害状態（jammed）、通信品質（signal_qual）、航跡（history）
links: 味方ユニット間（35km 以内）の通信エッジ一覧（from_id, to_id, quality）
クライアント → サーバー（InboundMsg）
type: "COMMAND": target_id、dest_lat、dest_lon を指定して針路・移動を設定
type: "SPOT_REPORT": 新規トラック情報（BOGEY-XX 等）を戦場状態へ登録
拡張の方向性
通信途絶（DDIL）と再送制御: ジャミング圏内でのパケットドロップや遅延、Swift 側でのローカルキューイングと再接続時同期を追加。
索敵・交戦ロジック: センサー範囲内の敵自動探知、ターゲットハンドオフ、迎撃シミュレーションの実装。
スキーマ厳格化: JSON から Protocol Buffers や CoT（Cursor on Target）形式への移行。
