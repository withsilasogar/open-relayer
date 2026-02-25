INSERT INTO chains (chain_id, name, display_name, rpc_url, chain_type, native_currency, block_time_ms, is_testnet, explorer_url) VALUES
(1,        'ethereum',  'Ethereum',         '', 'evm',    'ETH',   12000, false, 'https://etherscan.io'),
(137,      'polygon',   'Polygon',          '', 'evm',    'MATIC',  2000, false, 'https://polygonscan.com'),
(8453,     'base',      'Base',             '', 'evm',    'ETH',    2000, false, 'https://basescan.org'),
(42161,    'arbitrum',  'Arbitrum One',     '', 'evm',    'ETH',     250, false, 'https://arbiscan.io'),
(56,       'bsc',       'BNB Smart Chain',  '', 'evm',    'BNB',    3000, false, 'https://bscscan.com'),
(0,        'solana',    'Solana',           '', 'solana', 'SOL',     400, false, 'https://solscan.io'),
(11155111, 'sepolia',   'Sepolia Testnet',  '', 'evm',    'ETH',   12000, true,  'https://sepolia.etherscan.io');
